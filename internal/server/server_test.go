package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/tcarac/taskboard/internal/db"
	"github.com/tcarac/taskboard/internal/models"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	database, err := db.OpenAt(filepath.Join(t.TempDir(), "server-test.db"))
	if err != nil {
		t.Fatalf("db.OpenAt error = %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return New(db.NewStore(database), nil)
}

func doJSON(t *testing.T, srv *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestTicketHistoryEndpoints(t *testing.T) {
	srv := newTestServer(t)

	// Create project & team
	projRec := doJSON(t, srv, http.MethodPost, "/api/projects", map[string]any{
		"name":   "Platform",
		"prefix": "PLT",
	})
	if projRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/projects = %d: %s", projRec.Code, projRec.Body.String())
	}
	var proj models.Project
	json.Unmarshal(projRec.Body.Bytes(), &proj)

	teamRec := doJSON(t, srv, http.MethodPost, "/api/teams", map[string]any{"name": "Backend"})
	var team models.Team
	json.Unmarshal(teamRec.Body.Bytes(), &team)

	// Create ticket with dueDate & team
	ticketRec := doJSON(t, srv, http.MethodPost, "/api/tickets", map[string]any{
		"projectId": proj.ID,
		"title":     "Add timestamps",
		"priority":  "medium",
		"dueDate":   "2027-01-15",
		"teamId":    team.ID,
	})
	if ticketRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/tickets = %d: %s", ticketRec.Code, ticketRec.Body.String())
	}
	var ticket models.Ticket
	json.Unmarshal(ticketRec.Body.Bytes(), &ticket)

	if ticket.CreatedAt.IsZero() || ticket.UpdatedAt.IsZero() {
		t.Fatalf("expected non-zero createdAt/updatedAt")
	}
	if len(ticket.History) != 1 || ticket.History[0].EventType != "created" {
		t.Fatalf("expected created history event, got %+v", ticket.History)
	}

	// Move ticket
	if rec := doJSON(t, srv, http.MethodPost, "/api/tickets/"+ticket.ID+"/move", map[string]any{
		"status": "in_progress",
	}); rec.Code != http.StatusOK {
		t.Fatalf("POST move = %d: %s", rec.Code, rec.Body.String())
	}

	// Update priority, title, and clear dueDate & teamId
	if rec := doJSON(t, srv, http.MethodPut, "/api/tickets/"+ticket.ID, map[string]any{
		"priority": "high",
		"title":    "Add timestamps and history",
		"dueDate":  "",
		"teamId":   "",
	}); rec.Code != http.StatusOK {
		t.Fatalf("PUT update = %d: %s", rec.Code, rec.Body.String())
	}

	// Subtask add / toggle / delete via HTTP
	subRec := doJSON(t, srv, http.MethodPost, "/api/tickets/"+ticket.ID+"/subtasks", map[string]any{
		"title": "Verify UI",
	})
	if subRec.Code != http.StatusCreated {
		t.Fatalf("POST subtask = %d: %s", subRec.Code, subRec.Body.String())
	}
	var sub models.Subtask
	json.Unmarshal(subRec.Body.Bytes(), &sub)

	if rec := doJSON(t, srv, http.MethodPost, "/api/subtasks/"+sub.ID+"/toggle", nil); rec.Code != http.StatusOK {
		t.Fatalf("POST toggle subtask = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, srv, http.MethodDelete, "/api/subtasks/"+sub.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE subtask = %d: %s", rec.Code, rec.Body.String())
	}

	// Fetch history endpoint
	histRec := doJSON(t, srv, http.MethodGet, "/api/tickets/"+ticket.ID+"/history", nil)
	if histRec.Code != http.StatusOK {
		t.Fatalf("GET history = %d: %s", histRec.Code, histRec.Body.String())
	}
	var events []models.TicketEvent
	if err := json.Unmarshal(histRec.Body.Bytes(), &events); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	// created + moved + priority + title + dueDate + team + subtask_added + subtask_completed + subtask_deleted = 9
	if len(events) != 9 {
		t.Fatalf("expected 9 history events, got %d: %+v", len(events), events)
	}
	if events[0].EventType != "subtask_deleted" || events[1].EventType != "subtask_completed" || events[2].EventType != "subtask_added" {
		t.Fatalf("unexpected top subtask history order: %+v", events[:3])
	}

	// Error status checks: 400 validation
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   map[string]any
	}{
		{"invalid move status", http.MethodPost, "/api/tickets/" + ticket.ID + "/move", map[string]any{"status": "bogus"}},
		{"invalid update status", http.MethodPut, "/api/tickets/" + ticket.ID, map[string]any{"status": "bogus"}},
		{"invalid priority", http.MethodPut, "/api/tickets/" + ticket.ID, map[string]any{"priority": "extreme"}},
		{"invalid dueDate", http.MethodPut, "/api/tickets/" + ticket.ID, map[string]any{"dueDate": "2027-99-99"}},
		{"empty title", http.MethodPut, "/api/tickets/" + ticket.ID, map[string]any{"title": "  "}},
	} {
		rec := doJSON(t, srv, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Error status checks: 404 not found
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   map[string]any
	}{
		{"missing ticket history", http.MethodGet, "/api/tickets/nonexistent/history", nil},
		{"missing ticket add subtask", http.MethodPost, "/api/tickets/nonexistent/subtasks", map[string]any{"title": "Test"}},
		{"missing subtask toggle", http.MethodPost, "/api/subtasks/nonexistent/toggle", nil},
	} {
		rec := doJSON(t, srv, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: expected 404, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}
}
