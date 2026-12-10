package search

import (
	"slices"
	"strings"

	"github.com/rokasklive/ozy/internal/catalog"
)

const (
	calendarEvents           = "calendar_events"
	calendarAvailability     = "calendar_availability"
	calendarFreeBusy         = "calendar_free_busy"
	calendarRoomAvailability = "calendar_room_availability"
	calendarBookEvent        = "calendar_book_event"
	calendarTravelSearch     = "calendar_travel_search"
	calendarTravelBook       = "calendar_travel_book"
)

func calendarCapability(op string, words []string, text, provider string) (string, string) {
	head := words[0]
	scoped := calendarProvider(provider) || hasAny(words, "calendar", "calendars", "schedule", "agenda")
	if scoped && calendarTravelObject(words[1:]) {
		switch {
		case head == "book" || head == "reserve":
			return calendarTravelBook, ""
		case (op == "search" || op == "lookup") && (head == "find" || head == "search" || head == "look"):
			return calendarTravelSearch, ""
		}
	}
	if scoped && (head == "schedule" || head == "book") && calendarEventObject(words[1:]) {
		return calendarBookEvent, "Create a scheduled calendar event"
	}

	read := op == "lookup" || op == "search" || op == "list"
	question := op == "" && slices.Contains([]string{"am", "do", "is", "are", "how", "when", "will", "check"}, head)
	stateWords := hasAny(words, "free", "available", "availability", "busy", "freebusy", "clear")
	personalStatus := personalCalendarStatus(words)
	personalAgenda := (strings.Contains(text, " do i have ") || strings.Contains(text, " have i got ")) &&
		hasAny(words, "events", "appointments", "meetings", "booked")

	explicitFreeBusy := hasAny(words, "freebusy") || strings.Contains(text, " free busy ")
	group := hasAny(words, "calendars", "both", "everyone", "everybody", "attendees", "participants") ||
		explicitFreeBusy && hasAny(words, "team", "group")
	if (read || question || op == "compare") && scoped && stateWords && group {
		return calendarFreeBusy, "Check free busy availability across calendars"
	}
	if !read && !question {
		return "", ""
	}
	if stateWords && (strings.Contains(text, " meeting room ") || strings.Contains(text, " conference room ")) {
		return calendarRoomAvailability, "Find available meeting room resources"
	}

	implicitQuestion := question || head == "what" || strings.HasPrefix(text, " show me when ")
	personalLookup := implicitQuestion && (personalStatus || personalAgenda) && calendarTimeReference(words)
	if !scoped && !personalLookup {
		return "", ""
	}
	if strings.Contains(text, " free to ") && !hasAny(words, "meet", "call", "chat", "talk") {
		return "", ""
	}
	availability := personalStatus || explicitFreeBusy || hasAny(words, "availability") ||
		strings.Contains(text, " open slot ") || strings.Contains(text, " free slot ") ||
		strings.Contains(text, " available slot ") || strings.Contains(text, " free time ") ||
		strings.Contains(text, " room in ") || strings.Contains(text, " how busy ") ||
		strings.Contains(text, " calendar is clear ") || strings.Contains(text, " calendar is free ")
	if availability {
		return calendarAvailability, "Check calendar availability for scheduled events"
	}
	if hasAny(words, "events", "appointments", "meetings", "booked") ||
		scoped && (strings.Contains(text, " on my schedule ") || strings.Contains(text, " on my calendar ") ||
			strings.Contains(text, " calendar look like ")) {
		return calendarEvents, "List scheduled calendar events"
	}
	return "", ""
}

func calendarEventObject(words []string) bool {
	for i, word := range words {
		if word == "for" || word == "with" || word == "to" || topicMarkers[word] {
			words = words[:i]
			break
		}
	}
	return hasAny(words, "meeting", "appointment", "event", "debrief", "interview", "call", "sync") &&
		!hasAny(words, "email", "message", "reminder", "notification", "report", "job", "export")
}

func calendarTravelObject(words []string) bool {
	for _, word := range words {
		switch word {
		case "a", "an", "me", "us", "some", "for", "up":
			continue
		case "flight", "flights", "hotel", "hotels":
			return true
		default:
			return false
		}
	}
	return false
}

func personalCalendarStatus(words []string) bool {
	for i, word := range words {
		if word != "i" || i+1 == len(words) {
			continue
		}
		next := i + 1
		if slices.Contains([]string{"am", "m", "be"}, words[next]) {
			next++
		} else if i == 0 || words[i-1] != "am" {
			continue
		}
		for next < len(words) && slices.Contains([]string{"still", "already", "currently"}, words[next]) {
			next++
		}
		if next < len(words) && (slices.Contains([]string{"free", "available", "busy", "booked"}, words[next]) ||
			words[next] == "tied" && next+1 < len(words) && words[next+1] == "up") {
			return true
		}
	}
	return false
}

func calendarTimeReference(words []string) bool {
	if hasAny(words, "today", "tomorrow", "tonight", "morning", "afternoon", "evening", "lunch", "noon", "midnight",
		"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday", "weekend", "week") {
		return true
	}
	for i := 1; i < len(words); i++ {
		word := words[i-1]
		if word == "at" || word == "around" || word == "before" || word == "after" {
			next := words[i][0]
			if next >= '0' && next <= '9' {
				return true
			}
		}
	}
	return false
}

func calendarProvider(provider string) bool {
	return slices.Contains([]string{"gcalendar", "apple-calendar", "outlook-calendar", "caldav"}, provider)
}

func calendarToolMatches(operation, action string, tool catalog.Tool) bool {
	name := splitIdentifier(tool.DownstreamToolName + " " + tool.Title)
	description := operationWords(tool.Description)
	if !calendarProvider(tool.ServerID) && !hasAny(name, "calendar", "calendars") &&
		!hasAny(description, "calendar", "calendars") {
		return false
	}

	read := action == "" || action == "lookup" || action == "list" || action == "search" || action == "execute"
	freeBusy := read && (hasAny(name, "availability", "freebusy") ||
		slices.Contains(name, "free") && slices.Contains(name, "busy"))
	events := (action == "list" || action == "search" || action == "lookup") &&
		hasAny(name, "events", "appointments", "meetings", "agenda", "schedule")
	switch operation {
	case calendarEvents:
		return events
	case calendarAvailability:
		return freeBusy || events
	case calendarFreeBusy:
		return freeBusy && (hasAny(name, "calendars", "attendees", "participants") ||
			hasAny(description, "calendars", "attendees", "participants") ||
			calendarArrayArgument(tool, "calendar", "calendars", "attendees", "participants"))
	case calendarRoomAvailability:
		return freeBusy && (hasAny(name, "room", "rooms", "resource", "resources") ||
			hasAny(description, "room", "rooms", "resource", "resources") ||
			calendarArrayArgument(tool, "room", "rooms", "resource", "resources"))
	case calendarBookEvent:
		return action == "create" && hasAny(name, "event", "events", "meeting", "meetings", "appointment", "appointments")
	case calendarTravelSearch:
		return (action == "search" || action == "lookup") && hasAny(name, "flight", "flights", "hotel", "hotels", "inventory")
	case calendarTravelBook:
		return action == "create" && hasAny(name, "flight", "flights", "hotel", "hotels", "reservation")
	default:
		return false
	}
}

func calendarArrayArgument(tool catalog.Tool, terms ...string) bool {
	properties, _ := tool.InputSchema["properties"].(map[string]any)
	for name, property := range properties {
		schema, _ := property.(map[string]any)
		if schema["type"] == "array" && hasAny(splitIdentifier(name), terms...) {
			return true
		}
	}
	return false
}
