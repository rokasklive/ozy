package search

import (
	"path"
	"strings"

	"github.com/rokasklive/ozy/internal/catalog"
)

const (
	wikiSearch      = "wiki_search"
	wikiRead        = "wiki_read"
	localFileSearch = "local_file_search"
	localFileRead   = "local_file_read"
)

func documentCapability(op string, words []string, raw, provider string) (string, string) {
	head := words[0]
	implicitLookup := head == "open" || head == "do" || head == "is" || head == "are"
	if op != "lookup" && op != "search" && (op != "" || !implicitLookup) {
		return "", ""
	}

	// Limit artifact and action cues to the requested object before its topic.
	subject := words
	for i, word := range words {
		if topicMarkers[word] || word == "so" {
			subject = words[:i]
			break
		}
	}
	switch provider {
	case "confluence", "notion", "sharepoint":
		if wikiObject(subject) != wikiPage {
			return "", ""
		}
		if op != "search" && hasAny(subject, "id") {
			return wikiRead, "Read the documentation page by its page ID"
		}
		return wikiSearch, "Search documentation pages by topic"
	case "github", "gitlab", "gdrive":
		// Relative paths can also refer to files within a named remote service.
		return "", ""
	}

	if !hasLocalPath(raw) && !hasAny(subject, "local", "filesystem", "disk") {
		return "", ""
	}
	namedFile := hasTextFilename(raw)
	if !hasAny(subject, "file", "files", "readme", "changelog", "license", "licence", "makefile", "config") && !namedFile {
		return "", ""
	}
	if hasAny(subject, "folder", "folders", "directory", "directories") && !namedFile {
		return "", ""
	}
	if op == "search" || hasAny(subject, "find", "locate") || head == "look" {
		return localFileSearch, "Search for local files by name or contents"
	}
	switch head {
	case "read", "open", "show", "get", "fetch", "retrieve":
		return localFileRead, "Read the contents of a local file"
	case "what":
		if hasAny(words, "contents", "inside", "in", "say", "says", "written") {
			return localFileRead, "Read the contents of a local file"
		}
	}
	return "", ""
}

const (
	wikiPage  = "page"
	wikiOther = "other"
)

func wikiObject(words []string) string {
	for i, word := range words {
		switch word {
		case "page", "pages", "article", "articles", "document", "documents", "doc", "docs", "documentation",
			"documented", "runbook", "runbooks", "guide", "guides", "handbook", "handbooks", "post", "posts", "writeup", "writeups":
			return wikiPage
		case "write":
			if i+1 < len(words) && words[i+1] == "up" {
				return wikiPage
			}
		case "attachment", "attachments", "comment", "comments", "permission", "permissions", "user", "users":
			return wikiOther
		}
	}
	if hasAny(words, "wiki") {
		return wikiPage
	}
	return ""
}

func hasTextFilename(query string) bool {
	for _, word := range strings.Fields(query) {
		switch strings.ToLower(path.Ext(strings.Trim(word, "()[]{}<>\"'\x60.,:;?!"))) {
		case ".md", ".markdown", ".txt", ".rst", ".adoc", ".log", ".csv", ".tsv", ".json", ".jsonc",
			".yaml", ".yml", ".toml", ".ini", ".cfg", ".conf", ".xml":
			return true
		}
	}
	return false
}

// Document operations distinguish finding an artifact from opening its contents.
// Names and titles identify the object, with descriptions covering generic tools.
func documentToolMatches(operation, action string, tool catalog.Tool) bool {
	name := splitIdentifier(tool.DownstreamToolName + " " + tool.Title)
	description := operationWords(tool.Description)
	searches := action == "search" || action == "lookup" && hasAny(name, "find", "locate")
	reads := (action == "lookup" || action == "") && hasAny(name, "read", "get", "fetch", "retrieve", "open")
	switch operation {
	case wikiSearch, wikiRead:
		object := wikiObject(name)
		if object == "" {
			object = wikiObject(description)
		}
		return object == wikiPage && (operation == wikiSearch && searches || operation == wikiRead && reads)
	case localFileSearch, localFileRead:
		local := strings.EqualFold(tool.ServerID, "filesystem") ||
			hasAny(name, "local", "filesystem", "disk") || hasAny(description, "local", "filesystem", "disk")
		files := hasAny(name, "file", "files") || hasAny(description, "file", "files")
		if operation == localFileSearch {
			return searches && local && files
		}
		return reads && local && files
	default:
		return false
	}
}
