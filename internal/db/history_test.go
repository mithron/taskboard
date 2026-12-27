package db

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tcarac/taskboard/internal/models"
)

func openTestStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := OpenAt(dbPath)
	if err != nil {
		t.Fatalf("OpenAt(%q) error = %v", dbPath, err)
	}
	t.Cleanup(func() { database.Close() })
	return NewStore(database), database
}

func TestMigration003_BackfillsExistingTickets(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	database, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("sql.Open error = %v", err)
	}
	defer database.Close()

	if _, err := database.Exec(`CREATE TABLE schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		t.Fatalf("creating schema_migrations: %v", err)
	}

	for _, name := range []string{"001_initial.sql", "002_add_project_description.sql"} {
		content, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		if _, err := database.Exec(string(content)); err != nil {
			t.Fatalf("exec %s: %v", name, err)
		}
		if _, err := database.Exec("INSERT INTO schema_migrations (version) VALUES (?)", name); err != nil {
			t.Fatalf("recording %s: %v", name, err)
		}
	}

	if _, err := database.Exec(`INSERT INTO projects (id, name, prefix) VALUES ('p1', 'Legacy', 'LEG')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO tickets (id, project_id, number, title, status, created_at, updated_at) VALUES ('t1', 'p1', 1, 'Old Ticket', 'in_progress', '2026-01-01T10:00:00Z', '2026-01-01T10:00:00Z')`); err != nil {
		t.Fatalf("insert ticket: %v", err)
	}
	database.Close()

	migrated, err := OpenAt(dbPath)
	if err != nil {
		t.Fatalf("OpenAt migrate error = %v", err)
	}
	defer migrated.Close()

	store := NewStore(migrated)
	events, err := store.GetTicketHistory("t1")
	if err != nil {
		t.Fatalf("GetTicketHistory error = %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 backfilled event, got %d", len(events))
	}
	if events[0].EventType != "created" || events[0].Field != "status" || events[0].NewValue != "in_progress" {
		t.Fatalf("unexpected backfilled event: %+v", events[0])
	}
}

func TestTicketHistoryLifecycle(t *testing.T) {
	store, _ := openTestStore(t)

	proj, err := store.CreateProject(models.CreateProjectRequest{Name: "Platform", Prefix: "PLT"})
	if err != nil {
		t.Fatalf("CreateProject error = %v", err)
	}
	team, err := store.CreateTeam(models.CreateTeamRequest{Name: "Backend"})
	if err != nil {
		t.Fatalf("CreateTeam error = %v", err)
	}
	lblBug, err := store.CreateLabel(models.CreateLabelRequest{Name: "bug", Color: "#ef4444"})
	if err != nil {
		t.Fatalf("CreateLabel error = %v", err)
	}
	lblUrgent, err := store.CreateLabel(models.CreateLabelRequest{Name: "urgent", Color: "#f97316"})
	if err != nil {
		t.Fatalf("CreateLabel error = %v", err)
	}

	ticket, err := store.CreateTicket(models.CreateTicketRequest{
		ProjectID: proj.ID,
		Title:     "Initial title",
		Priority:  "medium",
	})
	if err != nil {
		t.Fatalf("CreateTicket error = %v", err)
	}
	if len(ticket.History) != 1 {
		t.Fatalf("expected 1 created event, got %d", len(ticket.History))
	}
	if ticket.History[0].EventType != "created" || ticket.History[0].NewValue != "todo" {
		t.Fatalf("unexpected created event: %+v", ticket.History[0])
	}
	initialUpdated := ticket.UpdatedAt

	// Move missing ticket returns nil, nil
	missing, err := store.MoveTicket("does-not-exist", models.MoveTicketRequest{Status: "done"})
	if err != nil || missing != nil {
		t.Fatalf("expected (nil, nil) for missing ticket, got (%+v, %v)", missing, err)
	}

	// Move to same status should NOT create a duplicate moved event
	if _, err := store.MoveTicket(ticket.ID, models.MoveTicketRequest{Status: "todo"}); err != nil {
		t.Fatalf("MoveTicket same status error = %v", err)
	}
	afterNoop, _ := store.GetTicket(ticket.ID)
	if len(afterNoop.History) != 1 {
		t.Fatalf("expected no duplicate moved event, got %d events", len(afterNoop.History))
	}

	// Move to in_progress records moved event
	time.Sleep(5 * time.Millisecond)
	moved, err := store.MoveTicket(ticket.ID, models.MoveTicketRequest{Status: "in_progress"})
	if err != nil {
		t.Fatalf("MoveTicket error = %v", err)
	}
	if !moved.UpdatedAt.After(initialUpdated) {
		t.Fatalf("expected UpdatedAt to advance after move")
	}
	if len(moved.History) != 2 {
		t.Fatalf("expected 2 events after move, got %d", len(moved.History))
	}
	if moved.History[0].EventType != "moved" || moved.History[0].OldValue != "todo" || moved.History[0].NewValue != "in_progress" {
		t.Fatalf("unexpected moved event: %+v", moved.History[0])
	}

	// Update with unchanged values should not add events
	sameStatus := "in_progress"
	samePriority := "medium"
	sameTitle := "Initial title"
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{
		Status:   &sameStatus,
		Priority: &samePriority,
		Title:    &sameTitle,
	}); err != nil {
		t.Fatalf("UpdateTicket noop error = %v", err)
	}
	afterUnchanged, _ := store.GetTicket(ticket.ID)
	if len(afterUnchanged.History) != 2 {
		t.Fatalf("expected 2 events after unchanged update, got %d", len(afterUnchanged.History))
	}

	// Update multiple fields + set team, dueDate, labels
	newTitle := "Updated title"
	newDesc := "Added details"
	newPriority := "high"
	newDue := "2026-12-31"
	newTeam := team.ID
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{
		Title:       &newTitle,
		Description: &newDesc,
		Priority:    &newPriority,
		DueDate:     &newDue,
		TeamID:      &newTeam,
		Labels:      []string{lblUrgent.ID, lblBug.ID},
	}); err != nil {
		t.Fatalf("UpdateTicket error = %v", err)
	}

	afterUpdate, _ := store.GetTicket(ticket.ID)
	// 2 prior + title + description + priority + dueDate + team + labels = 8
	if len(afterUpdate.History) != 8 {
		t.Fatalf("expected 8 events after multi-field update, got %d: %+v", len(afterUpdate.History), afterUpdate.History)
	}

	foundFields := map[string]models.TicketEvent{}
	for _, ev := range afterUpdate.History {
		if ev.EventType == "updated" {
			foundFields[ev.Field] = ev
		}
	}
	if got := foundFields["team"]; got.NewValue != "Backend" {
		t.Fatalf("expected team name Backend, got %+v", got)
	}
	if got := foundFields["labels"]; got.NewValue != "bug, urgent" {
		t.Fatalf("expected labels 'bug, urgent', got %+v", got)
	}
	if got := foundFields["dueDate"]; got.NewValue != "2026-12-31" {
		t.Fatalf("expected dueDate 2026-12-31, got %+v", got)
	}
	if got := foundFields["priority"]; got.OldValue != "medium" || got.NewValue != "high" {
		t.Fatalf("unexpected priority event: %+v", got)
	}

	// Clear team and dueDate
	empty := ""
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{
		TeamID:  &empty,
		DueDate: &empty,
	}); err != nil {
		t.Fatalf("UpdateTicket clear error = %v", err)
	}
	afterClear, _ := store.GetTicket(ticket.ID)
	if afterClear.TeamID != nil || afterClear.DueDate != nil {
		t.Fatalf("expected TeamID and DueDate to be cleared, got team=%v due=%v", afterClear.TeamID, afterClear.DueDate)
	}
	if len(afterClear.History) != 10 {
		t.Fatalf("expected 10 events after clearing team and dueDate, got %d", len(afterClear.History))
	}

	// Subtasks lifecycle
	beforeSubtask := afterClear.UpdatedAt
	time.Sleep(5 * time.Millisecond)
	sub, err := store.AddSubtask(ticket.ID, models.CreateSubtaskRequest{Title: "Write tests"})
	if err != nil {
		t.Fatalf("AddSubtask error = %v", err)
	}
	if _, err := store.ToggleSubtask(sub.ID); err != nil {
		t.Fatalf("ToggleSubtask complete error = %v", err)
	}
	if _, err := store.ToggleSubtask(sub.ID); err != nil {
		t.Fatalf("ToggleSubtask reopen error = %v", err)
	}
	if err := store.DeleteSubtask(sub.ID); err != nil {
		t.Fatalf("DeleteSubtask error = %v", err)
	}

	afterSubtasks, _ := store.GetTicket(ticket.ID)
	if !afterSubtasks.UpdatedAt.After(beforeSubtask) {
		t.Fatalf("expected UpdatedAt to advance after subtask events")
	}
	if len(afterSubtasks.History) != 14 {
		t.Fatalf("expected 14 events after subtask lifecycle, got %d", len(afterSubtasks.History))
	}

	// Verify newest-first ordering
	for i := 1; i < len(afterSubtasks.History); i++ {
		if afterSubtasks.History[i-1].CreatedAt.Before(afterSubtasks.History[i].CreatedAt) {
			t.Fatalf("history not sorted newest-first at index %d", i)
		}
	}

	// Delete cascades history
	if err := store.DeleteTicket(ticket.ID); err != nil {
		t.Fatalf("DeleteTicket error = %v", err)
	}
	remaining, err := store.GetTicketHistory(ticket.ID)
	if err != nil {
		t.Fatalf("GetTicketHistory after delete error = %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected 0 events after delete cascade, got %d", len(remaining))
	}
}

func TestClearData_ClearsTicketHistory(t *testing.T) {
	store, db := openTestStore(t)

	proj, err := store.CreateProject(models.CreateProjectRequest{Name: "Demo", Prefix: "DEM"})
	if err != nil {
		t.Fatalf("CreateProject error = %v", err)
	}
	if _, err := store.CreateTicket(models.CreateTicketRequest{ProjectID: proj.ID, Title: "Test"}); err != nil {
		t.Fatalf("CreateTicket error = %v", err)
	}

	if err := store.ClearData(); err != nil {
		t.Fatalf("ClearData error = %v", err)
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM ticket_history").Scan(&count); err != nil {
		t.Fatalf("count ticket_history error = %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 rows in ticket_history after ClearData, got %d", count)
	}
}
