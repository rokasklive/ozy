package search

import (
	"slices"
	"strings"
	"unicode"

	"github.com/rokasklive/ozy/internal/catalog"
)

type queryIntent struct {
	text        string
	lexicalText string
	operation   string
	channel     string
	provider    string
	exactServer bool
	conflict    bool
}

func parseIntent(query string, tools []catalog.Tool) queryIntent {
	provider, text, exactServer, conflict := providerScope(query, tools)
	words := operationWords(text)
	op, cue := queryCapability(words, text, provider)
	if cue != "" {
		text = cue + ". " + text
	}
	lexicalText := text
	if lexicalText == "" {
		lexicalText = query
	}
	return queryIntent{
		text: text, lexicalText: lexicalText, provider: provider, exactServer: exactServer, conflict: conflict,
		operation: op,
		channel:   deliveryChannel(words),
	}
}

// Familiar service names can be recognized even when a service has no tools.
// Server IDs from the catalog also work, including custom IDs via server:ID.
var providerAliases = map[string]string{
	"atlassian confluence": "confluence", "confluence": "confluence",
	"atlassian jira": "jira", "jira": "jira", "github": "github", "gitlab": "gitlab",
	"linear": "linear",
	"slack":  "slack", "gmail": "gmail", "google calendar": "gcalendar", "gcalendar": "gcalendar",
	"apple calendar": "apple-calendar", "icloud calendar": "apple-calendar", "outlook calendar": "outlook-calendar",
	"google drive": "gdrive", "microsoft teams": "teams", "ms teams": "teams",
	"notion": "notion", "sharepoint": "sharepoint",
	"postgresql": "postgres", "postgres": "postgres", "opengrok": "opengrok",
	"mysql": "mysql", "sqlite": "sqlite", "sql server": "mssql",
	"outlook": "outlook", "whatsapp": "whatsapp", "salesforce": "salesforce", "stripe": "stripe",
}

func providerScope(query string, tools []catalog.Tool) (provider, text string, exact, conflict bool) {
	servers := make(map[string]bool, len(tools))
	for _, tool := range tools {
		servers[strings.ToLower(tool.ServerID)] = true
	}
	words := strings.Fields(query)
	kept := make([]string, 0, len(words))
	topic := false
	for i := 0; i < len(words); {
		word := providerWord(words[i])
		matched, n := "", 0
		if id, ok := strings.CutPrefix(word, "server:"); ok && id != "" {
			matched, n = id, 1
			exact = true
		} else {
			matched, n = naturalProvider(words, i, servers, topic)
		}
		if n == 0 {
			topic = topic || topicMarkers[word]
			kept = append(kept, words[i])
			i++
			continue
		}
		conflict = conflict || (provider != "" && provider != matched)
		provider = matched
		if before := qualifierStart(kept); before < len(kept) {
			kept = kept[:before]
		}
		i += n
	}
	if len(kept) == len(words) {
		return "", query, false, false
	}
	return provider, strings.Join(kept, " "), exact, conflict
}

var providerQualifiers = map[string]bool{
	"in": true, "on": true, "from": true, "use": true, "using": true, "via": true, "through": true, "against": true, "over": true,
}

var topicMarkers = map[string]bool{
	"about": true, "containing": true, "mentioning": true, "saying": true, "titled": true, "when": true,
}

func providerWord(word string) string {
	return strings.TrimFunc(strings.ToLower(word), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func qualifierStart(words []string) int {
	end := len(words)
	i := end - 1
	if i >= 0 && slices.Contains([]string{"the", "my", "our"}, providerWord(words[i])) {
		i--
	}
	if i >= 0 && providerQualifiers[providerWord(words[i])] {
		return i
	}
	return end
}

func naturalProvider(words []string, i int, servers map[string]bool, topic bool) (string, int) {
	qualified := qualifierStart(words[:i]) < i
	if topic && !qualified {
		return "", 0
	}
	word := providerWord(words[i])
	for n := min(2, len(words)-i); n >= 1; n-- {
		name := word
		if n == 2 {
			name += " " + providerWord(words[i+1])
		}
		id, known := providerAliases[name]
		if known && (qualified || i == 0 || i+n < len(words) && providerObjects[providerWord(words[i+n])]) {
			return id, n
		}
	}
	if servers[word] && qualified && len(word) >= 3 {
		return word, 1
	}
	return "", 0
}

func (intent queryIntent) allowsProvider(tool catalog.Tool) bool {
	if intent.provider == "" {
		return true
	}
	id := strings.ToLower(tool.ServerID)
	if id == intent.provider {
		return true
	}
	if intent.exactServer {
		return false
	}
	if providerAliases[id] == intent.provider {
		return true
	}
	// An integration can expose multiple products under one server ID. Use
	// product names in tool names and titles to distinguish those individual tools.
	name := " " + strings.Join(splitIdentifier(tool.DownstreamToolName), " ") + " "
	title := " " + strings.Join(operationWords(tool.Title), " ") + " "
	for alias, provider := range providerAliases {
		if provider == intent.provider && (strings.Contains(name, " "+alias+" ") || strings.Contains(title, " "+alias+" ")) {
			return true
		}
	}
	return false
}

var providerObjects = map[string]bool{
	"article": true, "branch": true, "channel": true, "channels": true, "code": true, "comment": true,
	"document": true, "documents": true, "guide": true, "runbook": true,
	"agenda": true, "appointment": true, "appointments": true, "availability": true, "calendar": true,
	"event": true, "events": true, "issue": true, "issues": true, "mailbox": true,
	"message": true, "messages": true, "page": true, "pages": true, "project": true,
	"pull": true, "repository": true, "search": true, "ticket": true, "tickets": true,
	"wiki": true,
}

var operationAliases = map[string]string{
	"find": "lookup", "get": "lookup", "retrieve": "lookup", "fetch": "lookup",
	"show": "lookup", "see": "lookup", "look": "lookup", "locate": "lookup", "read": "lookup", "trace": "lookup",
	"search": "search", "list": "list", "browse": "list",
	"add": "create", "create": "create", "make": "create", "new": "create", "book": "create", "schedule": "create",
	"run": "execute", "execute": "execute", "select": "execute",
	"save": "write", "write": "write", "overwrite": "write",
	"send": "send", "post": "send", "notify": "send", "broadcast": "send",
	"reply": "comment", "comment": "comment",
	"change": "update", "edit": "update", "modify": "update", "update": "update", "alter": "update",
	"reschedule": "reschedule", "share": "share",
	"accept": "accept", "decline": "decline", "rsvp": "respond", "respond": "respond",
	"rename": "rename", "copy": "copy", "duplicate": "copy", "move": "move",
	"delete": "delete", "remove": "delete", "cancel": "cancel",
	"close": "close", "reopen": "reopen", "merge": "merge", "approve": "approve", "reject": "reject",
	"assign": "assign", "reassign": "assign", "archive": "archive", "restore": "restore",
	"react": "react", "export": "export", "import": "import", "convert": "convert",
	"transcribe": "transcribe", "translate": "translate", "resize": "resize", "charge": "charge",
	"compare": "compare", "publish": "publish", "upload": "upload", "render": "render",
}

func operationWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func requestWords(words []string) []string {
	for _, prefix := range [][]string{
		{"please"}, {"could", "you"}, {"would", "you"}, {"can", "you"},
		{"please"}, {"help", "me"}, {"i", "need", "a", "tool", "to"},
		{"i", "need", "to"}, {"i", "want", "to"}, {"find", "a", "tool", "to"},
		{"find", "a", "tool", "that", "can"}, {"find", "out", "how", "to"},
		{"let", "s"}, {"to"},
	} {
		if len(words) > len(prefix) && slices.Equal(words[:len(prefix)], prefix) {
			words = words[len(prefix):]
		}
	}
	return words
}

func requestedOperation(words []string) string {
	if op := primaryOperation(words); op != "" {
		return op
	}
	// An agent can also send a short keyword query such as "issue delete".
	if len(words) >= 2 && len(words) <= 3 {
		switch last := operationAliases[words[len(words)-1]]; last {
		case "delete", "close", "reopen", "approve", "merge", "rename", "assign", "archive", "restore":
			return last
		}
	}
	return ""
}

// Add capability language to a few common paraphrases for both rankers.
// Canonical cues describe operations, independent of downstream tool names.
func queryCapability(words []string, raw, provider string) (op, cue string) {
	words = requestWords(words)
	op = requestedOperation(words)
	if len(words) == 0 {
		return op, ""
	}
	text := " " + strings.Join(words, " ") + " "
	question := slices.Contains([]string{"what", "where", "which"}, words[0])
	if op == "" && question {
		op = "lookup"
	}
	lookup := op == "lookup" || op == "search"
	database := isDatabaseProvider(provider) || hasAny(words, "database", "sql")
	repository := provider == "github" || provider == "gitlab" || hasAny(words, "branch", "repo", "repository")
	tracker := provider == "jira" || provider == "linear"
	openingDefect := slices.Contains([]string{"file", "log", "raise"}, words[0])
	rowRequest := slices.Contains([]string{"give", "pull", "all", "each", "every"}, words[0])
	switch {
	case op == "send" && (words[0] == "notify" || words[0] == "broadcast" || strings.Contains(text, " heads up ")):
		return op, "Send a notification message"
	case words[0] == "ping" && hasAny(words, "team", "crew", "folks", "people", "channel"):
		return "send", "Post a chat message"
	case (op == "" || op == "send") && strings.HasPrefix(text, " drop a note ") && (provider != "" || strings.Contains(text, " in ")):
		return "send", "Post a message"
	case op == "write" && (strings.Contains(text, " to sms ") || strings.Contains(text, " via sms ")):
		return "send", "Send a text message"
	case lookup && hasAny(words, "definition", "defined", "declared", "declaration") &&
		(provider == "opengrok" || words[0] == "trace" || hasAny(words, "code", "source", "symbol", "method", "function", "class") || hasCodeIdentifier(raw)):
		return "definition", "Find the source code symbol definition"
	case repository && (hasAny(words, "pr", "prs") || strings.Contains(text, " pull request ") || strings.Contains(text, " pull requests ")) && op == "create":
		return op, "Create a pull request"
	case repository && hasAny(words, "pr", "prs") && lookup:
		return op, "Search existing pull requests"
	case op == "create" && (tracker || openingDefect) && hasAny(words, "bug", "defect", "issue", "ticket"):
		return op, "Create an issue to report a bug or defect"
	case tracker && lookup && hasAny(words, "issues", "bugs", "defects", "regressions", "incidents", "tickets"):
		return op, "Search reported issues in the issue tracker"
	case lookup && hasAny(words, "email", "emails", "inbox", "mailbox") && (provider == "gmail" || provider == "outlook"):
		return op, "Search email messages in the mailbox"
	case (op == "" || op == "lookup") && (strings.Contains(text, " fish out ") || strings.Contains(text, " track down ") || strings.Contains(text, " dig up ")) &&
		(slices.Contains(words, "chat") || slices.Contains(words, "conversation") || slices.Contains(words, "thread")):
		return "search", "Search past messages"
	case lookup && question && database && hasAny(words, "datasets", "relations", "tables", "views"):
		return "enumerate", "List database tables and views"
	case (lookup || op == "" && rowRequest) && database && asksForRows(words):
		return "execute", "Query matching database rows with a read-only SQL SELECT"
	case op == "lookup" && hasAny(words, "records", "rows") && slices.Contains(words, "warehouse"):
		return "execute", "Query records in the database with SQL"
	case lookup && hasAny(words, "folder", "folders", "directory", "directories") &&
		(hasLocalPath(raw) || slices.Contains(words, "local")):
		return "enumerate", "List local files and subdirectories"
	case op == "" && words[0] == "put" && strings.Contains(text, " on disk "):
		return "write", "Write a file to disk"
	}
	if documentOp, documentCue := documentCapability(op, words, raw, provider); documentOp != "" {
		return documentOp, documentCue
	}
	if calendarOp, calendarCue := calendarCapability(op, words, text, provider); calendarOp != "" {
		return calendarOp, calendarCue
	}
	return op, ""
}

func hasAny(words []string, terms ...string) bool {
	return slices.ContainsFunc(terms, func(term string) bool { return slices.Contains(words, term) })
}

func isDatabaseProvider(provider string) bool {
	switch provider {
	case "postgres", "mysql", "sqlite", "mssql":
		return true
	default:
		return false
	}
}

func asksForRows(words []string) bool {
	if hasAny(words, "rows", "records") {
		return true
	}
	return hasAny(words, "all", "each", "every") &&
		hasAny(words, "that", "whose", "where", "before", "after", "between", "ending", "during", "since") &&
		!hasAny(words, "image", "images", "rendered", "pdf", "video", "audio")
}

func hasCodeIdentifier(query string) bool {
	for _, word := range strings.Fields(query) {
		if len(splitIdentifier(word)) > len(operationWords(word)) ||
			strings.Contains(word, "_") && len(operationWords(word)) >= 2 {
			return true
		}
	}
	return false
}

func hasLocalPath(query string) bool {
	for _, word := range strings.Fields(query) {
		word = strings.TrimLeft(word, "(\"'\x60")
		if len(word) >= 3 && unicode.IsLetter(rune(word[0])) && word[1] == ':' && (word[2] == '/' || word[2] == '\\') {
			return true
		}
		for _, prefix := range []string{"/", "~/", "./", "../", ".\\", "..\\"} {
			if strings.HasPrefix(word, prefix) && !strings.HasPrefix(word, "//") {
				return true
			}
		}
	}
	return false
}

func primaryOperation(words []string) string {
	if len(words) == 0 {
		return ""
	}
	switch words[0] {
	case "add", "create", "leave":
		if slices.Contains(words, "comment") {
			return "comment"
		}
	case "file", "log", "raise":
		if slices.Contains(words, "bug") || slices.Contains(words, "issue") || slices.Contains(words, "defect") {
			return "create"
		}
	case "open", "start":
		if slices.Contains(words, "pull") || slices.Contains(words, "pr") || slices.Contains(words, "issue") {
			return "create"
		}
	case "pull":
		if len(words) > 1 && words[1] == "up" {
			return "lookup"
		}
	case "give":
		if strings.Contains(" "+strings.Join(words, " ")+" ", " heads up ") {
			return "send"
		}
	}
	return operationAliases[words[0]]
}

func splitIdentifier(name string) []string {
	var spaced strings.Builder
	var previous rune
	for _, r := range name {
		if unicode.IsUpper(r) && (unicode.IsLower(previous) || unicode.IsDigit(previous)) {
			spaced.WriteByte(' ')
		}
		spaced.WriteRune(r)
		previous = r
	}
	return operationWords(spaced.String())
}

// Prefer names and titles over descriptions. A search tool can mention create
// or delete in prose without implementing either action.
func toolOperation(tool catalog.Tool) string {
	for _, text := range []string{tool.DownstreamToolName, tool.Title} {
		words := splitIdentifier(text)
		for i := range words {
			if found := primaryOperation(words[i:]); found != "" {
				return found
			}
		}
	}
	return primaryOperation(operationWords(tool.Description))
}

func deliveryChannel(words []string) string {
	for i, word := range words {
		switch {
		case topicMarkers[word]:
			return ""
		case word == "email" || word == "emails":
			return "email"
		case word == "sms" || word == "text" && i+1 < len(words) && words[i+1] == "message":
			return "sms"
		}
	}
	return ""
}

func (intent queryIntent) compatible(tool catalog.Tool) bool {
	if intent.conflict || !intent.allowsProvider(tool) {
		return false
	}
	if intent.operation == "" {
		return true
	}

	action := toolOperation(tool)
	switch intent.operation {
	case "lookup", "search", "list":
		return action == "" || action == "search" || action == "list" || action == "lookup" || action == "execute"
	case "enumerate":
		return action == "list" || action == "lookup"
	case "definition":
		return hasAny(splitIdentifier(tool.DownstreamToolName+" "+tool.Title), "definition", "definitions", "declaration", "declarations")
	case wikiSearch, wikiRead, localFileSearch, localFileRead:
		return documentToolMatches(intent.operation, action, tool)
	case calendarEvents, calendarAvailability, calendarFreeBusy, calendarRoomAvailability, calendarBookEvent, calendarTravelSearch, calendarTravelBook:
		return calendarToolMatches(intent.operation, action, tool)
	case "send":
		return action == "send" && (intent.channel == "" ||
			deliveryChannel(operationWords(tool.DownstreamToolName+" "+tool.Title+" "+tool.Description)) == intent.channel)
	default:
		return action == intent.operation
	}
}
