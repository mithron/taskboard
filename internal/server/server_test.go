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

	// Create project
	projRec := doJSON(t, srv, http.MethodPost, "/api/projects", map[string]any{
		"name":   "Platform",
		"prefix": "PLT",
	})
	if projRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/projects = %d: %s", projRec.Code, projRec.Body.String())
	}
	var proj models.Project
	json.Unmarshal(projRec.Body.Bytes(), &proj)

	// Create ticket
	ticketRec := doJSON(t, srv, http.MethodPost, "/api/tickets", map[string]any{
		"projectId": proj.ID,
		"title":     "Add timestamps",
		"priority":  "medium",
	})
	if ticketRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/tickets = %d: %s", ticketRec.Code, ticketRec.Body.String())
	}
	var ticket models.Ticket
	json.Unmarshal(ticketRec.Body.Bytes(), &ticket)

	if ticket.CreatedAt.IsZero() || ticket.UpdatedAt.IsZero() {
		t.Fatalf("expected non-zero createdAt/updatedAt, got %v / %v", ticket.CreatedAt, ticket.UpdatedAt)
	}
	if len(ticket.History) != 1 || ticket.History[0].EventType != "created" {
		t.Fatalf("expected created history event, got %+v", ticket.History)
	}

	// Move ticket
	moveRec := doJSON(t, srv, http.MethodPost, "/api/tickets/"+ticket.ID+"/move", map[string]any{
		"status": "in_progress",
	})
	if moveRec.Code != http.StatusOK {
		t.Fatalf("POST /api/tickets/%s/move = %d: %s", ticket.ID, moveRec.Code, moveRec.Body.String())
	}

	// Update priority and title
	updRec := doJSON(t, srv, http.MethodPut, "/api/tickets/"+ticket.ID, map[string]any{
		"priority": "high",
		"title":    "Add timestamps and history",
	})
	if updRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/tickets/%s = %d: %s", ticket.ID, updRec.Code, updRec.Body.String())
	}

	// Fetch history endpoint
	histRec := doJSON(t, srv, http.MethodGet, "/api/tickets/"+ticket.ID+"/history", nil)
	if histRec.Code != http.StatusOK {
		t.Fatalf("GET /api/tickets/%s/history = %d: %s", ticket.ID, histRec.Code, histRec.Body.String())
	}
	var events []models.TicketEvent
	if err := json.Unmarshal(histRec.Body.Bytes(), &events); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	// created + moved + priority + title = 4
	if len(events) != 4 {
		t.Fatalf("expected 4 history events, got %d: %+v", len(events), events)
	}

	foundMoved := false
	for _, ev := range events {
		if ev.EventType == "moved" && ev.OldValue == "todo" && ev.NewValue == "in_progress" {
			foundMoved = true
		}
	}
	if !foundMoved {
		t.Fatalf("expected moved event todo -> in_progress in %+v", events)
	}

	// Non-existent ticket returns 404
	notFoundRec := doJSON(t, srv, http.MethodGet, "/api/tickets/nonexistent/history", nil)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for nonexistent ticket history, got %d", notFoundRec.Code)
	}
}
