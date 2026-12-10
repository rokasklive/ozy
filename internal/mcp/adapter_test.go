package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rokasklive/ozy/internal/broker"
	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/config"
	"github.com/rokasklive/ozy/internal/downstream"
	"github.com/rokasklive/ozy/internal/index"
	"github.com/rokasklive/ozy/internal/search"
)

func connect(t *testing.T) *mcpsdk.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	serverT, clientT := mcpsdk.NewInMemoryTransports()
	adapter := New(StaticProvider(broker.NewSkeleton(catalog.NewMemory())), "test", "")

	go func() { _ = adapter.Server().Run(ctx, serverT) }()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func textPayload(t *testing.T, res *mcpsdk.CallToolResult) map[string]any {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("tool result had no content")
	}
	tc, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("content[0] is %T, want *TextContent", res.Content[0])
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(tc.Text), &payload); err != nil {
		t.Fatalf("content is not valid JSON: %v", err)
	}
	return payload
}

// textContent returns the raw text of the first content block, without
// assuming it is JSON — used for callTool, whose payload is now surfaced
// directly rather than wrapped in an Ozy envelope.
func textContent(t *testing.T, res *mcpsdk.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("tool result had no content")
	}
	tc, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("content[0] is %T, want *TextContent", res.Content[0])
	}
	return tc.Text
}

func TestAdapter_AdvertisesExactlyTwoTools(t *testing.T) {
	cs := connect(t)
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	got := make(map[string]bool)
	for _, tool := range list.Tools {
		got[tool.Name] = true
	}
	want := []string{"findTool", "callTool"}
	if len(list.Tools) != len(want) {
		t.Errorf("advertised %d tools, want %d: %v", len(list.Tools), len(want), got)
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("missing tool %q", name)
		}
	}
}

func TestAdapter_FindToolReturnsCatalogEmptyShape(t *testing.T) {
	cs := connect(t)
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "findTool",
		Arguments: map[string]any{"query": "search confluence"},
	})
	if err != nil {
		t.Fatalf("CallTool(findTool): %v", err)
	}
	payload := textPayload(t, res)
	if payload["decision"] != "catalog_empty" {
		t.Errorf("decision = %v, want catalog_empty", payload["decision"])
	}
	if payload["agentInstruction"] == "" || payload["agentInstruction"] == nil {
		t.Error("findTool response must include an agentInstruction")
	}
}

// swapProvider is a BrokerProvider whose broker can be swapped at runtime, used
// to assert the adapter reads the broker per request rather than capturing it.
type swapProvider struct {
	mu sync.Mutex
	b  broker.Broker
}

func (s *swapProvider) Broker() broker.Broker {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b
}

func (s *swapProvider) set(b broker.Broker) {
	s.mu.Lock()
	s.b = b
	s.mu.Unlock()
}

// TestAdapter_ReadsBrokerPerRequestSeesSwap covers task 2.4: a background
// provisioning pass that swaps the runtime's broker (lexical -> hybrid) must be
// visible to an already-serving adapter, because the adapter reads the provider
// on each call. Here the swap goes empty-catalog -> primed-catalog mid-session.
func TestAdapter_ReadsBrokerPerRequestSeesSwap(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	prov := &swapProvider{b: broker.NewSkeleton(catalog.NewMemory())}

	serverT, clientT := mcpsdk.NewInMemoryTransports()
	adapter := New(prov, "test", "")
	go func() { _ = adapter.Server().Run(ctx, serverT) }()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	// Before swap: empty catalog yields catalog_empty.
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "findTool",
		Arguments: map[string]any{"query": "search confluence"},
	})
	if err != nil {
		t.Fatalf("CallTool(findTool) before swap: %v", err)
	}
	if got := textPayload(t, res)["decision"]; got != "catalog_empty" {
		t.Fatalf("before swap decision = %v, want catalog_empty", got)
	}

	// Swap in a primed catalog-backed broker, as a background provisioning pass would.
	store := catalog.NewMemory()
	_ = store.PutTool(context.Background(), catalog.Tool{
		ToolRef:            "atlassian.confluence_search",
		ServerID:           "atlassian",
		DownstreamToolName: "confluence_search",
		Title:              "Confluence Search",
		Description:        "Search Confluence wiki",
		ServerStatus:       catalog.ServerOnline,
		CallableNow:        true,
	})
	prov.set(broker.NewLive(store, &config.Config{}, fakeLiveConnector{}, search.New(store, nil)))

	// After swap: the same session now sees the primed broker.
	res, err = cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "findTool",
		Arguments: map[string]any{"query": "search confluence"},
	})
	if err != nil {
		t.Fatalf("CallTool(findTool) after swap: %v", err)
	}
	if got := textPayload(t, res)["decision"]; got != "use" {
		t.Errorf("after swap decision = %v, want use (adapter must read broker per request)", got)
	}
}

type fakeLiveConnector struct {
	results []downstream.Result
}

func (f fakeLiveConnector) ConnectAll(context.Context, *config.Config) []downstream.Result {
	return f.results
}

func (fakeLiveConnector) Connect(_ context.Context, _ string, _ config.ServerConfig) downstream.Result {
	return downstream.Result{ServerID: "unused"}
}

type fakeLiveSession struct {
	tools []*mcpsdk.Tool
	err   error
}

func (f fakeLiveSession) ListTools(context.Context, *mcpsdk.ListToolsParams) (*mcpsdk.ListToolsResult, error) {
	return &mcpsdk.ListToolsResult{Tools: f.tools}, f.err
}

func (fakeLiveSession) CallTool(context.Context, *mcpsdk.CallToolParams) (*mcpsdk.CallToolResult, error) {
	return &mcpsdk.CallToolResult{}, nil
}

func (fakeLiveSession) Close() error { return nil }

func connectLive(t *testing.T) *mcpsdk.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	store := catalog.NewMemory()
	_ = store.PutTool(context.Background(), catalog.Tool{
		ToolRef:            "atlassian.confluence_search",
		ServerID:           "atlassian",
		DownstreamToolName: "confluence_search",
		Title:              "Confluence Search",
		Description:        "Search Confluence wiki",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"query": map[string]any{"type": "string"}},
		},
		ServerStatus: catalog.ServerOnline,
		CallableNow:  true,
	})

	serverT, clientT := mcpsdk.NewInMemoryTransports()
	adapter := New(StaticProvider(broker.NewLive(store, &config.Config{}, fakeLiveConnector{}, search.New(store, nil))), "test", "")

	go func() { _ = adapter.Server().Run(ctx, serverT) }()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestAdapter_FindToolReturnsLiveDiscoveredTools(t *testing.T) {
	cs := connectLive(t)
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "findTool",
		Arguments: map[string]any{"query": "search"},
	})
	if err != nil {
		t.Fatalf("CallTool(findTool): %v", err)
	}
	payload := textPayload(t, res)
	if payload["decision"] != "use" {
		t.Errorf("decision = %v, want use (catalog-backed)", payload["decision"])
	}
	selToolRef, _ := payload["selectedToolRef"].(string)
	if selToolRef != "atlassian.confluence_search" {
		t.Errorf("selectedToolRef = %v, want atlassian.confluence_search", payload["selectedToolRef"])
	}
	if payload["agentInstruction"] == "" || payload["agentInstruction"] == nil {
		t.Error("findTool response must include an agentInstruction")
	}
}

func TestAdapter_FindToolReportsEmptyLiveDiscovery(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	emptyConnector := fakeLiveConnector{results: []downstream.Result{
		{
			ServerID: "atlassian",
			Session:  fakeLiveSession{}, // zero tools
		},
	}}

	serverT, clientT := mcpsdk.NewInMemoryTransports()
	adapter := New(StaticProvider(broker.NewLive(catalog.NewMemory(), &config.Config{}, emptyConnector, search.New(catalog.NewMemory(), nil))), "test", "")

	go func() { _ = adapter.Server().Run(ctx, serverT) }()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "findTool",
		Arguments: map[string]any{"query": "search"},
	})
	if err != nil {
		t.Fatalf("CallTool(findTool): %v", err)
	}
	payload := textPayload(t, res)
	if payload["decision"] != "catalog_empty" && payload["decision"] != "no_good_match" {
		t.Errorf("decision = %v, want catalog_empty or no_good_match (catalog-backed, no indexed tools)", payload["decision"])
	}
	if payload["agentInstruction"] == "" || payload["agentInstruction"] == nil {
		t.Error("zero-tools response must include an agentInstruction")
	}
}

func TestAdapter_IntegrationWithFixtureDownstreamServer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	// Create a fixture downstream MCP server with real tools.
	dsServer := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fixture-downstream", Version: "0"}, nil)
	mcpsdk.AddTool(dsServer, &mcpsdk.Tool{
		Name:        "fixture_search",
		Title:       "Fixture Search",
		Description: "Search fixture data",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"query": map[string]any{"type": "string"}},
		},
	}, func(context.Context, *mcpsdk.CallToolRequest, map[string]any) (*mcpsdk.CallToolResult, any, error) {
		return &mcpsdk.CallToolResult{}, nil, nil
	})
	mcpsdk.AddTool(dsServer, &mcpsdk.Tool{
		Name:        "fixture_read",
		Title:       "Fixture Read",
		Description: "Read fixture data",
	}, func(context.Context, *mcpsdk.CallToolRequest, map[string]any) (*mcpsdk.CallToolResult, any, error) {
		return &mcpsdk.CallToolResult{}, nil, nil
	})
	dsServerT, dsClientT := mcpsdk.NewInMemoryTransports()
	go func() { _ = dsServer.Run(ctx, dsServerT) }()

	// Build a Connector that routes to the fixture server.
	connector := downstream.New(downstream.WithTransportFactory(
		func(_ string, _ config.ServerConfig) (mcpsdk.Transport, error) {
			return dsClientT, nil
		},
	))

	// Create the live broker backed by the fixture connector.
	store := catalog.NewMemory()
	_ = store.PutTool(context.Background(), catalog.Tool{
		ToolRef:            "fixture.fixture_search",
		ServerID:           "fixture",
		DownstreamToolName: "fixture_search",
		Title:              "Fixture Search",
		Description:        "Search fixture data",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"query": map[string]any{"type": "string"}},
		},
		ServerStatus: catalog.ServerOnline,
		CallableNow:  true,
	})
	_ = store.PutTool(context.Background(), catalog.Tool{
		ToolRef:            "fixture.fixture_read",
		ServerID:           "fixture",
		DownstreamToolName: "fixture_read",
		Title:              "Fixture Read",
		Description:        "Read fixture data",
		ServerStatus:       catalog.ServerOnline,
		CallableNow:        true,
	})
	liveBroker := broker.NewLive(store, &config.Config{
		MCP: map[string]config.ServerConfig{
			"fixture": {Type: "local", Enabled: true},
		},
	}, connector, search.New(store, nil))

	// Wire the MCP adapter.
	ozyServerT, ozyClientT := mcpsdk.NewInMemoryTransports()
	adapter := New(StaticProvider(liveBroker), "test", "")
	go func() { _ = adapter.Server().Run(ctx, ozyServerT) }()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ozyClientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	// Verify Ozy advertises exactly its two tools.
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	got := make(map[string]bool)
	for _, tool := range list.Tools {
		got[tool.Name] = true
	}
	for _, name := range []string{"findTool", "callTool"} {
		if !got[name] {
			t.Errorf("missing Ozy tool %q", name)
		}
	}

	// Call findTool and verify catalog-backed fixture tools are returned.
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "findTool",
		Arguments: map[string]any{"query": "search"},
	})
	if err != nil {
		t.Fatalf("CallTool(findTool): %v", err)
	}
	payload := textPayload(t, res)
	if payload["decision"] != "use" {
		t.Fatalf("decision = %v, want use (catalog-backed)", payload["decision"])
	}
	sel, ok := payload["selected"].(map[string]any)
	if !ok || sel["toolRef"] != "fixture.fixture_search" {
		t.Fatalf("selected = %v, want fixture.fixture_search", payload["selected"])
	}
	if payload["alternatives"] != nil {
		t.Errorf("alternatives = %v, want no unrelated runner-up", payload["alternatives"])
	}

	lookup, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "findTool", Arguments: map[string]any{"toolRef": "fixture.fixture_search"},
	})
	if err != nil || lookup.IsError {
		t.Fatalf("findTool by reference = %+v, %v", lookup, err)
	}
	schema := textPayload(t, lookup)
	input, _ := schema["inputSchema"].(map[string]any)
	props, _ := input["properties"].(map[string]any)
	if schema["toolRef"] != "fixture.fixture_search" || props["query"] == nil {
		t.Fatalf("findTool by reference should give the exact schema: %+v", schema)
	}

	absent, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "findTool", Arguments: map[string]any{"query": "translate this recording into French"},
	})
	if err != nil || absent.IsError {
		t.Fatalf("absent capability = %+v, %v", absent, err)
	}
	refusal := textPayload(t, absent)
	if refusal["decision"] != "no_good_match" || refusal["selectedToolRef"] != nil || refusal["nextAction"] == nil {
		t.Fatalf("absent capability should abstain with retry guidance: %+v", refusal)
	}
}

func TestAdapter_CallToolReturnsStructuredFailure(t *testing.T) {
	cs := connect(t)
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "callTool",
		Arguments: map[string]any{"toolRef": "atlassian.confluence_search", "arguments": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("CallTool(callTool): %v", err)
	}
	if !res.IsError {
		t.Error("callTool failure should set IsError")
	}
	payload := textPayload(t, res)
	if payload["ok"] != false {
		t.Errorf("ok = %v, want false", payload["ok"])
	}
	errObj, ok := payload["error"].(map[string]any)
	if !ok {
		t.Fatalf("error field = %v, want object", payload["error"])
	}
	if errObj["type"] == "" || errObj["type"] == nil {
		t.Error("failure must carry an error.type")
	}
	if errObj["agentInstruction"] == "" || errObj["agentInstruction"] == nil {
		t.Error("failure must carry an agentInstruction")
	}
}

func TestAdapter_CallToolInvokesFixtureDownstreamAndNormalizesResult(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	// Factory: spawns a fresh fixture downstream server with one echo tool on
	// each connect. Each connect gets a fresh in-memory transport pair because
	// net.Pipe-backed transports are single-session.
	factory := func(_ string, _ config.ServerConfig) (mcpsdk.Transport, error) {
		dsServerT, dsClientT := mcpsdk.NewInMemoryTransports()
		dsServer := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fixture-downstream", Version: "0"}, nil)
		mcpsdk.AddTool(dsServer, &mcpsdk.Tool{
			Name:        "fixture_echo",
			Title:       "Fixture Echo",
			Description: "Echo the supplied text argument back",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"text": map[string]any{"type": "string"}},
			},
		}, func(_ context.Context, _ *mcpsdk.CallToolRequest, args map[string]any) (*mcpsdk.CallToolResult, any, error) {
			text, _ := args["text"].(string)
			return &mcpsdk.CallToolResult{
				Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "echo: " + text}},
			}, nil, nil
		})
		go func() { _ = dsServer.Run(ctx, dsServerT) }()
		return dsClientT, nil
	}

	connector := downstream.New(downstream.WithTransportFactory(factory))
	liveBroker := broker.NewLive(catalog.NewMemory(), &config.Config{
		MCP: map[string]config.ServerConfig{
			"fixture": {Type: "local", Enabled: true},
		},
	}, connector, search.New(catalog.NewMemory(), nil))

	ozyServerT, ozyClientT := mcpsdk.NewInMemoryTransports()
	adapter := New(StaticProvider(liveBroker), "test", "")
	go func() { _ = adapter.Server().Run(ctx, ozyServerT) }()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ozyClientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	// Downstream tools must not leak through the adapter surface.
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(list.Tools) != 2 {
		t.Errorf("advertised %d tools, want 2: %+v", len(list.Tools), list.Tools)
	}
	advertised := make(map[string]bool, len(list.Tools))
	for _, tool := range list.Tools {
		advertised[tool.Name] = true
	}
	for _, name := range []string{"findTool", "callTool"} {
		if !advertised[name] {
			t.Errorf("missing advertised tool %q", name)
		}
	}
	for _, name := range []string{"fixture_echo", "fixture_read", "fixture_search"} {
		if advertised[name] {
			t.Errorf("downstream tool %q leaked into the advertised set", name)
		}
	}

	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "callTool",
		Arguments: map[string]any{
			"toolRef":   "fixture.fixture_echo",
			"arguments": map[string]any{"text": "hello"},
		},
	})
	if err != nil {
		t.Fatalf("CallTool(callTool): %v", err)
	}
	if res.IsError {
		t.Fatalf("callTool returned IsError=true; content=%+v", res.Content)
	}
	// The downstream text payload is surfaced directly — not a JSON-stringified
	// Ozy envelope the agent must unwrap.
	got := textContent(t, res)
	if !strings.Contains(got, "hello") {
		t.Errorf("content = %q, want the raw downstream text containing %q", got, "hello")
	}
	if strings.Contains(got, `"toolRef"`) || strings.Contains(got, `"resultSummary"`) {
		t.Errorf("content = %q, want the raw payload, not a wrapped Ozy envelope", got)
	}
	// Ozy's call metadata rides alongside in _meta, exactly once.
	if res.Meta["toolRef"] != "fixture.fixture_echo" {
		t.Errorf("_meta.toolRef = %v, want fixture.fixture_echo", res.Meta["toolRef"])
	}
	if summary, _ := res.Meta["resultSummary"].(string); summary == "" {
		t.Error("_meta.resultSummary is empty, want non-empty")
	}
}

func TestAdapter_CallToolStructuredResultCarriedOnceInContent(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	factory := func(_ string, _ config.ServerConfig) (mcpsdk.Transport, error) {
		dsServerT, dsClientT := mcpsdk.NewInMemoryTransports()
		dsServer := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fixture-downstream", Version: "0"}, nil)
		mcpsdk.AddTool(dsServer, &mcpsdk.Tool{
			Name:        "fixture_struct",
			Title:       "Fixture Struct",
			Description: "Return a structured payload",
		}, func(context.Context, *mcpsdk.CallToolRequest, map[string]any) (*mcpsdk.CallToolResult, any, error) {
			return &mcpsdk.CallToolResult{
				StructuredContent: map[string]any{"count": float64(3), "items": []any{"a", "b"}},
			}, nil, nil
		})
		go func() { _ = dsServer.Run(ctx, dsServerT) }()
		return dsClientT, nil
	}

	connector := downstream.New(downstream.WithTransportFactory(factory))
	liveBroker := broker.NewLive(catalog.NewMemory(), &config.Config{
		MCP: map[string]config.ServerConfig{"fixture": {Type: "local", Enabled: true}},
	}, connector, search.New(catalog.NewMemory(), nil))

	ozyServerT, ozyClientT := mcpsdk.NewInMemoryTransports()
	adapter := New(StaticProvider(liveBroker), "test", "")
	go func() { _ = adapter.Server().Run(ctx, ozyServerT) }()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ozyClientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "callTool",
		Arguments: map[string]any{
			"toolRef":   "fixture.fixture_struct",
			"arguments": map[string]any{},
		},
	})
	if err != nil {
		t.Fatalf("CallTool(callTool): %v", err)
	}
	if res.IsError {
		t.Fatalf("callTool returned IsError=true; content=%+v", res.Content)
	}
	// The structured payload is carried once, as compact JSON in content, and is
	// not duplicated into StructuredContent (Ozy declares no outputSchema).
	if res.StructuredContent != nil {
		t.Errorf("StructuredContent = %v, want nil (single representation in content)", res.StructuredContent)
	}
	payload := textPayload(t, res)
	if payload["count"] != float64(3) {
		t.Errorf("content payload count = %v, want 3", payload["count"])
	}
	if res.Meta["toolRef"] != "fixture.fixture_struct" {
		t.Errorf("_meta.toolRef = %v, want fixture.fixture_struct", res.Meta["toolRef"])
	}
}

func TestAdapter_FindToolThenCallToolEndToEndWithoutIndex(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	factory := func(_ string, _ config.ServerConfig) (mcpsdk.Transport, error) {
		dsServerT, dsClientT := mcpsdk.NewInMemoryTransports()
		dsServer := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fixture-downstream", Version: "0"}, nil)
		mcpsdk.AddTool(dsServer, &mcpsdk.Tool{
			Name:        "fixture_echo",
			Title:       "Fixture Echo",
			Description: "Echo the supplied text argument back",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"text": map[string]any{"type": "string"}},
			},
		}, func(_ context.Context, _ *mcpsdk.CallToolRequest, args map[string]any) (*mcpsdk.CallToolResult, any, error) {
			text, _ := args["text"].(string)
			return &mcpsdk.CallToolResult{
				Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "echo: " + text}},
			}, nil, nil
		})
		mcpsdk.AddTool(dsServer, &mcpsdk.Tool{
			Name:        "fixture_read",
			Title:       "Fixture Read",
			Description: "Return a fixed fixture string",
		}, func(context.Context, *mcpsdk.CallToolRequest, map[string]any) (*mcpsdk.CallToolResult, any, error) {
			return &mcpsdk.CallToolResult{
				Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "fixture_read_payload"}},
			}, nil, nil
		})
		go func() { _ = dsServer.Run(ctx, dsServerT) }()
		return dsClientT, nil
	}

	connector := downstream.New(downstream.WithTransportFactory(factory))
	liveBroker := broker.NewLive(catalog.NewMemory(), &config.Config{
		MCP: map[string]config.ServerConfig{
			"fixture": {Type: "local", Enabled: true},
		},
	}, connector, search.New(catalog.NewMemory(), nil))

	ozyServerT, ozyClientT := mcpsdk.NewInMemoryTransports()
	adapter := New(StaticProvider(liveBroker), "test", "")
	go func() { _ = adapter.Server().Run(ctx, ozyServerT) }()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ozyClientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	// Catalog-backed findTool — catalog must be primed for use.
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "findTool",
		Arguments: map[string]any{"query": "read"},
	})
	if err != nil {
		t.Fatalf("CallTool(findTool): %v", err)
	}
	payload := textPayload(t, res)
	if payload["decision"] != "catalog_empty" && payload["decision"] != "use" {
		t.Fatalf("decision = %v, want catalog_empty or use (catalog-backed)", payload["decision"])
	}

	// CallTool remains live-gated — test it with a known toolRef.
	picked := "fixture.fixture_read"
	res, err = cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "callTool",
		Arguments: map[string]any{
			"toolRef":   picked,
			"arguments": map[string]any{},
		},
	})
	if err != nil {
		t.Fatalf("CallTool(callTool): %v", err)
	}
	if res.IsError {
		t.Fatalf("callTool returned IsError=true; content=%+v", res.Content)
	}
	got := textContent(t, res)
	if !strings.Contains(got, "fixture_read") {
		t.Errorf("content = %q, want the raw downstream text containing %q", got, "fixture_read")
	}
	if res.Meta["toolRef"] != picked {
		t.Errorf("_meta.toolRef = %v, want %q", res.Meta["toolRef"], picked)
	}
	if summary, _ := res.Meta["resultSummary"].(string); summary == "" {
		t.Error("_meta.resultSummary is empty, want non-empty")
	}
}

func TestIntegration_DaemonIndexesThenFindDescribeCall(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	// Build connector that creates fresh transport per call (index + callTool).
	connector := downstream.New(downstream.WithTransportFactory(
		func(_ string, _ config.ServerConfig) (mcpsdk.Transport, error) {
			sT, cT := mcpsdk.NewInMemoryTransports()
			srv := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fixture", Version: "0"}, nil)
			mcpsdk.AddTool(srv, &mcpsdk.Tool{
				Name:        "search",
				Title:       "Search Wiki",
				Description: "Search the internal wiki for documentation",
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{"query": map[string]any{"type": "string"}},
				},
			}, func(_ context.Context, _ *mcpsdk.CallToolRequest, args map[string]any) (*mcpsdk.CallToolResult, any, error) {
				q, _ := args["query"].(string)
				return &mcpsdk.CallToolResult{
					Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "results for: " + q}},
				}, nil, nil
			})
			go func() { _ = srv.Run(context.WithoutCancel(ctx), sT) }()
			return cT, nil
		},
	))
	store := catalog.NewMemory()
	cfg := &config.Config{
		MCP: map[string]config.ServerConfig{
			"fixture": {Type: "local", Enabled: true},
		},
	}

	// Index: populate catalog from fixture (simulates daemon startup indexing).
	idx := index.New(store, connector)
	summary := idx.Run(ctx, cfg)
	if summary.ServersReached != 1 || summary.ToolsIndexed != 1 {
		t.Fatalf("index summary = %+v, want 1 server, 1 tool", summary)
	}

	// Create broker backed by the indexed catalog.
	b := broker.NewLive(store, cfg, connector, search.New(store, nil))

	// Step 1: findTool returns use with a runner-up.
	fr, err := b.FindTool(ctx, "search wiki documentation")
	if err != nil {
		t.Fatalf("FindTool() error = %v", err)
	}
	if fr.Decision != "use" {
		t.Fatalf("decision = %q, want use", fr.Decision)
	}
	if fr.SelectedToolRef != "fixture.search" {
		t.Errorf("SelectedToolRef = %q, want fixture.search", fr.SelectedToolRef)
	}
	if len(fr.Alternatives) != 0 {
		// With only one tool, there should be no runner-up alternatives.
		t.Logf("alternatives = %d entries (no runner-up expected with single tool)", len(fr.Alternatives))
	}

	// Step 2: describeTool returns the exact schema.
	dr, err := b.DescribeTool(ctx, "fixture.search")
	if err != nil {
		t.Fatalf("DescribeTool() error = %v", err)
	}
	if dr.ToolRef != "fixture.search" {
		t.Errorf("DescribeTool.ToolRef = %q", dr.ToolRef)
	}
	if dr.InputSchema == nil {
		t.Fatal("DescribeTool.InputSchema is nil")
	}

	// Step 3: callTool succeeds.
	cr, err := b.CallTool(ctx, "fixture.search", map[string]any{"query": "test"})
	if err != nil {
		t.Fatalf("CallTool() error = %v", err)
	}
	if !cr.OK {
		t.Error("CallTool.OK = false, want true")
	}
}

func TestFindToolRequiresExactlyOneInput(t *testing.T) {
	cs := connect(t)
	ctx := context.Background()
	for _, args := range []map[string]any{
		{},
		{"query": "search wiki", "toolRef": "wiki.search"},
		{"query": "  "},
	} {
		result, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "findTool", Arguments: args})
		if err != nil || !result.IsError {
			t.Fatalf("findTool(%v) = %+v, %v; want an argument error", args, result, err)
		}
	}
	result, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "findTool", Arguments: map[string]any{"toolRef": "wiki.search"},
	})
	if err != nil || !result.IsError {
		t.Fatalf("unknown toolRef = %+v, %v; want a tool lookup error", result, err)
	}
	payload := textPayload(t, result)
	if detail, ok := payload["error"].(map[string]any); !ok || detail["type"] != "TOOL_NOT_FOUND" {
		t.Fatalf("unknown toolRef error = %v", payload)
	}
}
