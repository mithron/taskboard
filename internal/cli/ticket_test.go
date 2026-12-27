package cli

import (
	"path/filepath"
	"testing"

	"github.com/tcarac/taskboard/internal/db"
	"github.com/tcarac/taskboard/internal/models"
)

func TestTicketHistoryCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cli-test.db")
	database, err := db.OpenAt(path)
	if err != nil {
		t.Fatalf("db.OpenAt error = %v", err)
	}
	store := db.NewStore(database)
	proj, err := store.CreateProject(models.CreateProjectRequest{Name: "CLI", Prefix: "CLI"})
	if err != nil {
		database.Close()
		t.Fatalf("CreateProject error = %v", err)
	}
	ticket, err := store.CreateTicket(models.CreateTicketRequest{ProjectID: proj.ID, Title: "CLI History"})
	if err != nil {
		database.Close()
		t.Fatalf("CreateTicket error = %v", err)
	}
	if _, err := store.MoveTicket(ticket.ID, models.MoveTicketRequest{Status: "done"}); err != nil {
		database.Close()
		t.Fatalf("MoveTicket error = %v", err)
	}
	database.Close()

	// Existing ticket succeeds
	cmd := NewRootCmd(nil)
	cmd.SetArgs([]string{"--db", path, "ticket", "history", ticket.ID})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("ticket history command failed: %v", err)
	}

	// Missing ticket returns error
	cmdMissing := NewRootCmd(nil)
	cmdMissing.SetArgs([]string{"--db", path, "ticket", "history", "nonexistent"})
	if err := cmdMissing.Execute(); err == nil {
		t.Fatalf("expected error for missing ticket history")
	}
}
