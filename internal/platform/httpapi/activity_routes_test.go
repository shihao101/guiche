package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestParseActivityCursorPrefersLastEventID(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/v1/projects/project-1/events/stream?after=12", nil)
	request.Header.Set("Last-Event-ID", "27")

	cursor, err := parseActivityCursor(request)
	if err != nil {
		t.Fatalf("parse Last-Event-ID cursor: %v", err)
	}
	if cursor != 27 {
		t.Fatalf("activity cursor = %d, want Last-Event-ID 27", cursor)
	}
}

func TestParseActivityCursorUsesQueryFallback(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/v1/projects/project-1/events/stream?after=42", nil)

	cursor, err := parseActivityCursor(request)
	if err != nil {
		t.Fatalf("parse query activity cursor: %v", err)
	}
	if cursor != 42 {
		t.Fatalf("activity cursor = %d, want query cursor 42", cursor)
	}
}

func TestParseActivityCursorRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{"-1", "abc", "9223372036854775808"} {
		request := httptest.NewRequest("GET", "/api/v1/projects/project-1/events/stream", nil)
		request.Header.Set("Last-Event-ID", value)
		if _, err := parseActivityCursor(request); err == nil {
			t.Errorf("parse invalid Last-Event-ID %q: expected an error", value)
		}
	}
}
