package mcp

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/tcarac/taskboard/internal/db"
	"github.com/tcarac/taskboard/internal/models"
)

func newTestMCP(t *testing.T) (*MCPServer, *db.Store) {
	t.Helper()
	database, err := db.OpenAt(filepath.Join(t.TempDir(), "mcp-test.db"))
	if err != nil {
		t.Fatalf("db.OpenAt error = %v", err)
	}
	t.Cleanup(func() { database.Close() })
	store := db.NewStore(database)
	return NewServer(store), store
}

func TestMCPTicketHistoryTools(t *testing.T) {
	srv, store := newTestMCP(t)

	proj, err := store.CreateProject(models.CreateProjectRequest{Name: "MCP", Prefix: "MCP"})
	if err != nil {
		t.Fatalf("CreateProject error = %v", err)
	}
	ticket, err := store.CreateTicket(models.CreateTicketRequest{ProjectID: proj.ID, Title: "Test MCP"})
	if err != nil {
		t.Fatalf("CreateTicket error = %v", err)
	}
	if _, err := store.MoveTicket(ticket.ID, models.MoveTicketRequest{Status: "in_progress"}); err != nil {
		t.Fatalf("MoveTicket error = %v", err)
	}

	// get_ticket_history existing
	raw, _ := json.Marshal(map[string]string{"id": ticket.ID})
	res, err := srv.callTool("get_ticket_history", raw)
	if err != nil {
		t.Fatalf("get_ticket_history error = %v", err)
	}
	events, ok := res.([]models.TicketEvent)
	if !ok || len(events) != 2 {
		t.Fatalf("expected 2 TicketEvents, got %#v", res)
	}

	// Not-found consistency across tools
	missingRaw, _ := json.Marshal(map[string]any{"id": "nonexistent", "status": "done"})
	for _, tool := range []string{"get_ticket", "get_ticket_history", "update_ticket", "move_ticket"} {
		if _, err := srv.callTool(tool, missingRaw); err == nil {
			t.Fatalf("expected error for %s on nonexistent ticket", tool)
		}
	}

	// Invalid status on move_ticket returns error
	badMove, _ := json.Marshal(map[string]any{"id": ticket.ID, "status": "invalid"})
	if _, err := srv.callTool("move_ticket", badMove); err == nil {
		t.Fatalf("expected error for invalid status on move_ticket")
	}
}
