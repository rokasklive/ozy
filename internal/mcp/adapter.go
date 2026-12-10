// Package mcp adapts Ozy's broker to the agent-facing MCP surface.
//
// It exposes findTool and callTool and routes both through the shared broker.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rokasklive/ozy/internal/broker"
	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/contract"
)

const (
	maxBreadcrumbServers  = 12
	maxCapabilityServers  = 6
	maxCapabilityExamples = 2
)

// Only show MCP identifiers, never arbitrary descriptions or configuration.
var hintIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,39}$`)

// Breadcrumb summarizes enabled server names and examples from their indexed
// tools. Server names are available before discovery; examples are bounded.
func Breadcrumb(servers []string, tools []catalog.Tool) string {
	sorted := make([]string, 0, len(servers))
	for _, id := range servers {
		if hintIdentifier.MatchString(id) {
			sorted = append(sorted, id)
		}
	}
	if len(sorted) == 0 {
		return ""
	}
	sort.Strings(sorted)
	shown := sorted[:min(len(sorted), maxBreadcrumbServers)]
	overflow := len(servers) - len(shown)
	out := "Configured downstream servers: " + strings.Join(shown, ", ")
	if overflow > 0 {
		out += fmt.Sprintf(" (+%d more)", overflow)
	}
	out += ". Call findTool before using the browser or shell for their capabilities."
	if examples := capabilityExamples(shown, tools); len(examples) > 0 {
		out += " Indexed examples: " + strings.Join(examples, "; ") + "."
	}
	return out
}

func capabilityExamples(servers []string, tools []catalog.Tool) []string {
	byServer := make(map[string][]string, len(servers))
	for _, id := range servers {
		byServer[id] = nil
	}
	for _, tool := range tools {
		if names, enabled := byServer[tool.ServerID]; enabled && hintIdentifier.MatchString(tool.DownstreamToolName) {
			byServer[tool.ServerID] = append(names, tool.DownstreamToolName)
		}
	}
	var examples []string
	for _, id := range servers {
		names := byServer[id]
		if len(names) == 0 {
			continue
		}
		sort.Strings(names)
		examples = append(examples, id+" ("+strings.Join(names[:min(len(names), maxCapabilityExamples)], ", ")+")")
		if len(examples) == maxCapabilityServers {
			break
		}
	}
	return examples
}

const (
	// OzyFindDescription describes capability search and exact schema lookup.
	OzyFindDescription = "Find a downstream tool with hybrid semantic and keyword search. " +
		"Search for one capability with a short action, object, and required provider, for example 'search Jira issues with JQL'. " +
		"Put message text, record values, and other call arguments in callTool. Add server:ID to scope to an exact configured server. " +
		"Pass a known toolRef to get its exact input schema."

	// OzyCallDescription describes validated downstream invocation.
	OzyCallDescription = "Invoke a downstream tool by toolRef with arguments that match its input schema."

	// OzyServerInstructions guides clients before they list tools.
	OzyServerInstructions = "For downstream capabilities such as code search, documentation, databases, or external services, " +
		"call findTool first. Use its toolRef and schema with callTool. " +
		"Pass toolRef to findTool when you need an exact schema."
)

// BrokerProvider yields the current shared broker. The adapter reads it per request. *daemon.Daemon satisfies this.
type BrokerProvider interface {
	Broker() broker.Broker
}

// staticProvider wraps a fixed broker for callers and tests that do not swap.
type staticProvider struct{ b broker.Broker }

func (s staticProvider) Broker() broker.Broker { return s.b }

// StaticProvider adapts a fixed broker to a BrokerProvider for callers that
// never swap (evals, tests).
func StaticProvider(b broker.Broker) BrokerProvider { return staticProvider{b} }

// Adapter serves the Ozy MCP tools by delegating to a shared broker read from
// the provider on each call.
type Adapter struct {
	provider   BrokerProvider
	server     *mcpsdk.Server
	hintMu     sync.Mutex
	breadcrumb string
}

// New registers both Ozy tools and includes the initial breadcrumb in the
// initialize instructions and findTool description.
func New(p BrokerProvider, version, breadcrumb string) *Adapter {
	s := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name: "ozy", Title: "Ozy capability broker", Version: version,
	}, &mcpsdk.ServerOptions{Instructions: withBreadcrumb(OzyServerInstructions, breadcrumb)})
	a := &Adapter{provider: p, server: s, breadcrumb: breadcrumb}
	a.registerFindTool(breadcrumb)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name: "callTool", Title: "Invoke a tool through Ozy", Description: OzyCallDescription,
	}, a.handleCall)
	return a
}

func withBreadcrumb(base, breadcrumb string) string {
	if breadcrumb == "" {
		return base
	}
	return base + "\n\n" + breadcrumb
}

// UpdateBreadcrumb refreshes findTool's description and emits MCP's tool-list
// change notification when discovery changes the hints.
func (a *Adapter) UpdateBreadcrumb(breadcrumb string) {
	a.hintMu.Lock()
	defer a.hintMu.Unlock()
	if breadcrumb != a.breadcrumb {
		a.breadcrumb = breadcrumb
		a.registerFindTool(breadcrumb)
	}
}

func (a *Adapter) registerFindTool(breadcrumb string) {
	mcpsdk.AddTool(a.server, &mcpsdk.Tool{
		Name: "findTool", Title: "Find a tool for a capability",
		Description: withBreadcrumb(OzyFindDescription, breadcrumb),
	}, a.handleFind)
}

type findInput struct {
	Query   string `json:"query,omitempty" jsonschema:"Short capability query with an action, object, and provider when required"`
	ToolRef string `json:"toolRef,omitempty" jsonschema:"known Ozy tool reference whose exact input schema you want"`
}

type callInput struct {
	ToolRef   string         `json:"toolRef" jsonschema:"stable Ozy tool reference to invoke"`
	Arguments map[string]any `json:"arguments,omitempty" jsonschema:"arguments to pass to the downstream tool"`
}

// Server returns the MCP server with the two Ozy tools registered.
func (a *Adapter) Server() *mcpsdk.Server { return a.server }

// Serve runs the adapter over stdio until the client disconnects or ctx is done.
func (a *Adapter) Serve(ctx context.Context) error {
	return a.Server().Run(ctx, &mcpsdk.StdioTransport{})
}

func (a *Adapter) handleFind(ctx context.Context, _ *mcpsdk.CallToolRequest, in findInput) (*mcpsdk.CallToolResult, any, error) {
	in.Query, in.ToolRef = strings.TrimSpace(in.Query), strings.TrimSpace(in.ToolRef)
	if (in.Query == "") == (in.ToolRef == "") {
		err := &contract.Error{
			Type:             contract.ErrTypeArgumentValidationFailed,
			Message:          "Provide exactly one of query or toolRef.",
			AgentInstruction: "Pass query to discover a tool, or toolRef to read its exact schema.",
		}
		return jsonResult(contract.NewErrorEnvelope(err), true), nil, nil
	}
	if gate, ok := a.provider.(interface{ WaitForCatalog(context.Context) error }); ok {
		if err := gate.WaitForCatalog(ctx); err != nil {
			return jsonResult(contract.NewErrorEnvelope(findError(err)), true), nil, nil
		}
	}
	if in.ToolRef != "" {
		res, err := a.provider.Broker().DescribeTool(ctx, in.ToolRef)
		if err != nil {
			return jsonResult(contract.NewErrorEnvelope(asContractError(err)), true), nil, nil
		}
		return jsonResult(res, false), nil, nil
	}
	res, err := a.provider.Broker().FindTool(ctx, in.Query)
	if err != nil {
		// Never a null-with-success: a broker failure (for example an unreadable
		// catalog) is a labeled §9.3 envelope exactly like describe/call.
		return jsonResult(contract.NewErrorEnvelope(findError(err)), true), nil, nil
	}
	return jsonResult(res, false), nil, nil
}

// findError recovers the structured error from a findTool failure. Unlike
// invocation, a non-contract failure here is a local catalog/config problem,
// not a downstream one, so the synthesized type is CONFIG_ERROR.
func findError(err error) *contract.Error {
	var ce *contract.Error
	if errors.As(err, &ce) {
		return ce
	}
	return &contract.Error{
		Type:             contract.ErrTypeConfigError,
		Retryable:        true,
		Message:          "findTool failed: " + err.Error(),
		AgentInstruction: "Run `ozy doctor` to check catalog storage, then retry findTool.",
	}
}

func (a *Adapter) handleCall(ctx context.Context, _ *mcpsdk.CallToolRequest, in callInput) (*mcpsdk.CallToolResult, any, error) {
	res, err := a.provider.Broker().CallTool(ctx, in.ToolRef, in.Arguments)
	if err != nil {
		return jsonResult(contract.NewErrorEnvelope(asContractError(err)), true), nil, nil
	}
	return callResult(res), nil, nil
}

// callResult surfaces a successful callTool payload directly: a textual
// downstream result becomes readable text content, a structured result is
// preserved as structured content (with a JSON rendering for text-only
// clients), and Ozy's call metadata (toolRef, resultSummary, any nextActions)
// rides in _meta exactly once — never a second stringified copy of the whole
// §9.3 envelope wrapped around the payload. Actionable notices (truncation
// recovery, cache staleness) are appended as one separate trailing text block:
// major clients never show _meta to the model, so anything the agent must act
// on has to travel in content, while the payload block stays byte-identical.
func callResult(res *contract.CallResult) *mcpsdk.CallToolResult {
	out := &mcpsdk.CallToolResult{
		Meta: mcpsdk.Meta{
			"toolRef":       res.ToolRef,
			"resultSummary": res.ResultSummary,
		},
	}
	if len(res.NextActions) > 0 {
		out.Meta["nextActions"] = res.NextActions
	}
	switch v := res.Result.(type) {
	case nil:
		out.Content = []mcpsdk.Content{&mcpsdk.TextContent{Text: ""}}
	case string:
		out.Content = []mcpsdk.Content{&mcpsdk.TextContent{Text: v}}
	default:
		// Carry the structured payload once, as compact JSON in content. Ozy's
		// tools declare no outputSchema, so a second StructuredContent copy would
		// only duplicate the same bytes for an agent that reads content text.
		if data, err := json.Marshal(v); err == nil {
			out.Content = []mcpsdk.Content{&mcpsdk.TextContent{Text: string(data)}}
		} else {
			out.Content = []mcpsdk.Content{&mcpsdk.TextContent{Text: res.ResultSummary}}
		}
	}
	if notices := res.AllNotices(); len(notices) > 0 {
		out.Content = append(out.Content, &mcpsdk.TextContent{Text: "[ozy] " + strings.Join(notices, "\n[ozy] ")})
	}
	return out
}

// jsonResult wraps a contract value as a CallToolResult, carrying it once as
// compact JSON text in content. Ozy's tools declare no outputSchema, so a
// duplicate StructuredContent copy would only repeat the same payload to an
// agent that reads content text; pretty-printing would likewise spend tokens on
// whitespace the agent does not need.
func jsonResult(v any, isError bool) *mcpsdk.CallToolResult {
	data, err := json.Marshal(v)
	if err != nil {
		data = []byte(`{"ok":false,"error":{"type":"DOWNSTREAM_CALL_FAILED","message":"failed to encode response"}}`)
		isError = true
	}
	return &mcpsdk.CallToolResult{
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: string(data)}},
		IsError: isError,
	}
}

// asContractError recovers the structured error, synthesizing one if the broker
// ever returns a non-contract error so the response stays §9.3-shaped.
func asContractError(err error) *contract.Error {
	var ce *contract.Error
	if errors.As(err, &ce) {
		return ce
	}
	return &contract.Error{
		Type:             contract.ErrTypeDownstreamCallFailed,
		Retryable:        false,
		Message:          err.Error(),
		AgentInstruction: "Report this unexpected failure to the user; do not retry blindly.",
	}
}
