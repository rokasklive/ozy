package search

import (
	"context"
	"strings"
	"testing"

	"github.com/rokasklive/ozy/internal/catalog"
)

func TestCalendarOperationsWithCustomServerIDs(t *testing.T) {
	t.Parallel()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "work.get_agenda", ServerID: "work", DownstreamToolName: "get_agenda",
			Title: "Get Google Calendar Agenda", Description: "List scheduled events in a time window."},
		{ToolRef: "work.create_event", ServerID: "work", DownstreamToolName: "create_event",
			Title: "Create Google Calendar Event", Description: "Schedule a new meeting on a calendar."},
		{ToolRef: "work.decline_event", ServerID: "work", DownstreamToolName: "decline_event",
			Title: "Decline Google Calendar Event", Description: "Decline a meeting invitation on a calendar."},
		{ToolRef: "work.query_freebusy", ServerID: "work", DownstreamToolName: "query_freebusy",
			Title: "Google Calendar Free Busy", Description: "Return calendar availability.",
			InputSchema: map[string]any{"properties": map[string]any{"calendarIds": map[string]any{"type": "array"}}}},
		{ToolRef: "personal.list_events", ServerID: "personal", DownstreamToolName: "list_events",
			Title: "List personal calendar events", Description: "List scheduled items."},
		{ToolRef: "metrics.search_events", ServerID: "metrics", DownstreamToolName: "search_events",
			Title: "Search system events", Description: "Search monitoring events from application logs."},
	})
	sem := &fakeSemantic{available: true, hits: []SemanticHit{
		{ToolRef: "metrics.search_events", Score: .99},
		{ToolRef: "work.create_event", Score: .98},
		{ToolRef: "work.decline_event", Score: .97},
		{ToolRef: "personal.list_events", Score: .96},
		{ToolRef: "work.get_agenda", Score: .90},
		{ToolRef: "work.query_freebusy", Score: .72},
	}}
	engine := New(store, sem)
	for _, tc := range []struct{ query, want string }{
		{"Am I free after lunch on my Google Calendar?", "work.get_agenda"},
		{"Do I have anything booked at 3 server:work?", "work.get_agenda"},
		{"Show scheduled events in Google Calendar", "work.get_agenda"},
		{"Schedule a meeting in Google Calendar", "work.create_event"},
		{"Schedule a 30-minute debrief in Google Calendar", "work.create_event"},
		{"Schedule a meeting with the hotel in Google Calendar", "work.create_event"},
		{"Accept the calendar meeting invitation in Google Calendar", ""},
		{"Decline the calendar meeting invitation in Google Calendar", "work.decline_event"},
		{"Find when both attendees are free across calendars server:work", "work.query_freebusy"},
		{"Find when both attendees are free across calendars server:personal", ""},
		{"Find a free conference room at 2 in Google Calendar", ""},
		{"Book a hotel room on my Google Calendar", ""},
	} {
		t.Run(tc.query, func(t *testing.T) {
			ranking, err := engine.Find(context.Background(), tc.query)
			if err != nil {
				t.Fatal(err)
			}
			decision := Decide(ranking)
			if tc.want == "" {
				if decision.Verdict != DecisionNoGoodMatch || len(decision.Matches) != 0 {
					t.Fatalf("decision = %+v, want no_good_match", decision)
				}
			} else if decision.Selected == nil || decision.Selected.Tool.ToolRef != tc.want {
				t.Fatalf("decision = %+v, want %q", decision, tc.want)
			}
			for _, match := range decision.Matches {
				if tc.want != "" && strings.HasPrefix(tc.want, "work.") && match.Tool.ServerID != "work" {
					t.Errorf("found candidate %q outside provider scope", match.Tool.ToolRef)
				}
			}
		})
	}
}

func TestCalendarCueRequiresAvailabilityMeaning(t *testing.T) {
	t.Parallel()
	for _, query := range []string{
		"Is my streaming subscription free next month?",
		"Find a free calendar template for September",
		"Am I getting a free pass on Friday?",
		"Am I free to share this report tomorrow?",
		"Am I tied to the current plan through Friday?",
		"Show me the changelog if I'm free tomorrow",
		"Schedule an email for the calendar meeting",
	} {
		if got := parseIntent(query, nil); strings.HasPrefix(got.operation, "calendar_") {
			t.Errorf("operation for %q = %q, want no calendar normalization", query, got.operation)
		}
	}
}
