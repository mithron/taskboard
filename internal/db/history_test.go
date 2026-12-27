package db

import (
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"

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

func TestMigration003_BackfillsExistingTicketsAndSortsCorrectly(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	database, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("sql.Open error = %v", err)
	}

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
	// Legacy ISO-8601 row with 'T'
	if _, err := database.Exec(`INSERT INTO tickets (id, project_id, number, title, status, created_at, updated_at) VALUES ('t1', 'p1', 1, 'ISO Ticket', 'in_progress', '2026-01-01T10:00:00Z', '2026-01-01T10:00:00Z')`); err != nil {
		t.Fatalf("insert ticket t1: %v", err)
	}
	// Legacy SQLite CURRENT_TIMESTAMP format with space
	if _, err := database.Exec(`INSERT INTO tickets (id, project_id, number, title, status, created_at, updated_at) VALUES ('t2', 'p1', 2, 'Space Ticket', 'todo', '2026-01-01 10:00:00', '2026-01-01 10:00:00')`); err != nil {
		t.Fatalf("insert ticket t2: %v", err)
	}
	database.Close()

	migrated, err := OpenAt(dbPath)
	if err != nil {
		t.Fatalf("OpenAt migrate error = %v", err)
	}
	defer migrated.Close()

	store := NewStore(migrated)
	for _, tc := range []struct {
		id     string
		status string
	}{
		{"t1", "in_progress"},
		{"t2", "todo"},
	} {
		events, err := store.GetTicketHistory(tc.id)
		if err != nil {
			t.Fatalf("GetTicketHistory(%s) error = %v", tc.id, err)
		}
		if len(events) != 1 {
			t.Fatalf("expected 1 backfilled event for %s, got %d", tc.id, len(events))
		}
		if events[0].EventType != "created" || events[0].Field != "status" || events[0].NewValue != tc.status {
			t.Fatalf("unexpected backfilled event for %s: %+v", tc.id, events[0])
		}
		// Move ticket and verify moved event sorts FIRST (newer than backfilled created)
		moved, err := store.MoveTicket(tc.id, models.MoveTicketRequest{Status: "done"})
		if err != nil {
			t.Fatalf("MoveTicket(%s) error = %v", tc.id, err)
		}
		if len(moved.History) != 2 {
			t.Fatalf("expected 2 events for %s after move, got %d", tc.id, len(moved.History))
		}
		if moved.History[0].EventType != "moved" || moved.History[1].EventType != "created" {
			t.Fatalf("expected [moved, created] for %s, got [%s, %s]", tc.id, moved.History[0].EventType, moved.History[1].EventType)
		}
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

	blocker, err := store.CreateTicket(models.CreateTicketRequest{
		ProjectID: proj.ID,
		Title:     "Blocker ticket",
		Priority:  "high",
	})
	if err != nil {
		t.Fatalf("CreateTicket blocker error = %v", err)
	}

	ticket, err := store.CreateTicket(models.CreateTicketRequest{
		ProjectID: proj.ID,
		Title:     "Initial title",
		Priority:  "medium",
	})
	if err != nil {
		t.Fatalf("CreateTicket error = %v", err)
	}
	if !ticket.CreatedAt.Equal(ticket.UpdatedAt) {
		t.Fatalf("expected CreatedAt == UpdatedAt on create, got %v vs %v", ticket.CreatedAt, ticket.UpdatedAt)
	}
	if len(ticket.History) != 1 || ticket.History[0].EventType != "created" || ticket.History[0].NewValue != "todo" {
		t.Fatalf("unexpected created event: %+v", ticket.History)
	}
	initialUpdated := ticket.UpdatedAt
	initialPos := ticket.Position

	// Move missing ticket returns nil, nil
	missing, err := store.MoveTicket("does-not-exist", models.MoveTicketRequest{Status: "done"})
	if err != nil || missing != nil {
		t.Fatalf("expected (nil, nil) for missing ticket, got (%+v, %v)", missing, err)
	}

	// Same-status move with nil position is a complete no-op
	noopMove, err := store.MoveTicket(ticket.ID, models.MoveTicketRequest{Status: "todo"})
	if err != nil {
		t.Fatalf("MoveTicket same status error = %v", err)
	}
	if !noopMove.UpdatedAt.Equal(initialUpdated) || noopMove.Position != initialPos {
		t.Fatalf("expected same-status move to keep updatedAt and position unchanged")
	}
	if len(noopMove.History) != 1 {
		t.Fatalf("expected no duplicate moved event, got %d", len(noopMove.History))
	}

	// Move to in_progress records moved event
	moved, err := store.MoveTicket(ticket.ID, models.MoveTicketRequest{Status: "in_progress"})
	if err != nil {
		t.Fatalf("MoveTicket error = %v", err)
	}
	if !moved.UpdatedAt.After(initialUpdated) {
		t.Fatalf("expected UpdatedAt to advance after move")
	}
	if len(moved.History) != 2 || moved.History[0].EventType != "moved" || moved.History[0].OldValue != "todo" || moved.History[0].NewValue != "in_progress" {
		t.Fatalf("unexpected moved event: %+v", moved.History)
	}

	// Update with unchanged values is a complete no-op
	sameStatus := "in_progress"
	samePriority := "medium"
	sameTitle := "Initial title"
	noopUpd, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{
		Status:   &sameStatus,
		Priority: &samePriority,
		Title:    &sameTitle,
	})
	if err != nil {
		t.Fatalf("UpdateTicket noop error = %v", err)
	}
	if !noopUpd.UpdatedAt.Equal(moved.UpdatedAt) || len(noopUpd.History) != 2 {
		t.Fatalf("expected unchanged update to be a no-op, got updated=%v len=%d", noopUpd.UpdatedAt, len(noopUpd.History))
	}

	// Validation & FK rollback checks
	badStatus := "archived"
	if _, err := store.MoveTicket(ticket.ID, models.MoveTicketRequest{Status: badStatus}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid move status, got %v", err)
	}
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{Status: &badStatus}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid update status, got %v", err)
	}
	badPriority := "critical"
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{Priority: &badPriority}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid priority, got %v", err)
	}
	emptyTitle := "   "
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{Title: &emptyTitle}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for empty title, got %v", err)
	}
	badDue := "2026-13-45"
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{DueDate: &badDue}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid dueDate, got %v", err)
	}
	// Nonexistent label FK must fail and roll back
	newTitleAttempt := "Should rollback"
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{
		Title:  &newTitleAttempt,
		Labels: []string{"no-such-label"},
	}); err == nil {
		t.Fatalf("expected error for nonexistent label FK")
	}
	afterRollback, _ := store.GetTicket(ticket.ID)
	if afterRollback.Title != "Initial title" || len(afterRollback.History) != 2 {
		t.Fatalf("expected rollback on label FK failure, got title=%q history=%d", afterRollback.Title, len(afterRollback.History))
	}
	// Nonexistent blockedBy FK must fail and roll back
	if _, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{
		Title:     &newTitleAttempt,
		BlockedBy: []string{"no-such-ticket"},
	}); err == nil {
		t.Fatalf("expected error for nonexistent blockedBy FK")
	}

	// Update multiple fields + set team, dueDate, labels, blockedBy, status
	newTitle := "Updated title"
	newDesc := "Added details"
	newStatus := "done"
	newPriority := "high"
	newDue := "2026-12-31"
	newTeam := team.ID
	afterUpdate, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{
		Title:       &newTitle,
		Description: &newDesc,
		Status:      &newStatus,
		Priority:    &newPriority,
		DueDate:     &newDue,
		TeamID:      &newTeam,
		Labels:      []string{lblUrgent.ID, lblBug.ID},
		BlockedBy:   []string{blocker.ID},
	})
	if err != nil {
		t.Fatalf("UpdateTicket error = %v", err)
	}
	// 2 prior + status + priority + title + description + dueDate + team + labels + blockedBy = 10
	if len(afterUpdate.History) != 10 {
		t.Fatalf("expected 10 events after multi-field update, got %d: %+v", len(afterUpdate.History), afterUpdate.History)
	}

	foundFields := map[string]models.TicketEvent{}
	for _, ev := range afterUpdate.History {
		key := ev.EventType + ":" + ev.Field
		if _, exists := foundFields[key]; !exists {
			foundFields[key] = ev
		}
	}
	if got := foundFields["updated:team"]; got.NewValue != "Backend" {
		t.Fatalf("expected team name Backend, got %+v", got)
	}
	if got := foundFields["updated:labels"]; got.NewValue != "bug, urgent" {
		t.Fatalf("expected labels 'bug, urgent', got %+v", got)
	}
	if got := foundFields["updated:blockedBy"]; got.NewValue != blocker.DisplayKey() {
		t.Fatalf("expected blockedBy display key %q, got %+v", blocker.DisplayKey(), got)
	}
	if got := foundFields["moved:status"]; got.OldValue != "in_progress" || got.NewValue != "done" {
		t.Fatalf("expected moved in_progress -> done, got %+v", got)
	}

	// Clear team and dueDate
	empty := ""
	afterClear, err := store.UpdateTicket(ticket.ID, models.UpdateTicketRequest{
		TeamID:  &empty,
		DueDate: &empty,
	})
	if err != nil {
		t.Fatalf("UpdateTicket clear error = %v", err)
	}
	if afterClear.TeamID != nil || afterClear.DueDate != nil {
		t.Fatalf("expected TeamID and DueDate to be cleared")
	}
	if len(afterClear.History) != 12 {
		t.Fatalf("expected 12 events after clearing team and dueDate, got %d", len(afterClear.History))
	}

	// Subtask error checks
	if _, err := store.AddSubtask("does-not-exist", models.CreateSubtaskRequest{Title: "Nope"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound adding subtask to missing ticket, got %v", err)
	}
	if _, err := store.ToggleSubtask("does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound toggling missing subtask, got %v", err)
	}
	if err := store.DeleteSubtask("does-not-exist"); err != nil {
		t.Fatalf("expected nil deleting missing subtask, got %v", err)
	}

	// Subtask lifecycle WITHOUT time.Sleep must preserve exact causal order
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
	if len(afterSubtasks.History) != 16 {
		t.Fatalf("expected 16 events after subtask lifecycle, got %d", len(afterSubtasks.History))
	}
	wantTop := []string{"subtask_deleted", "subtask_reopened", "subtask_completed", "subtask_added"}
	for i, want := range wantTop {
		if afterSubtasks.History[i].EventType != want {
			t.Fatalf("history[%d] = %q, want %q", i, afterSubtasks.History[i].EventType, want)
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

func TestConcurrentDeleteSubtask_RecordsExactlyOneEvent(t *testing.T) {
	store, _ := openTestStore(t)

	proj, err := store.CreateProject(models.CreateProjectRequest{Name: "Race", Prefix: "RCE"})
	if err != nil {
		t.Fatalf("CreateProject error = %v", err)
	}
	ticket, err := store.CreateTicket(models.CreateTicketRequest{ProjectID: proj.ID, Title: "Concurrent"})
	if err != nil {
		t.Fatalf("CreateTicket error = %v", err)
	}
	sub, err := store.AddSubtask(ticket.ID, models.CreateSubtaskRequest{Title: "Only once"})
	if err != nil {
		t.Fatalf("AddSubtask error = %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- store.DeleteSubtask(sub.ID)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent DeleteSubtask error = %v", err)
		}
	}

	events, err := store.GetTicketHistory(ticket.ID)
	if err != nil {
		t.Fatalf("GetTicketHistory error = %v", err)
	}
	deletedCount := 0
	for _, ev := range events {
		if ev.EventType == "subtask_deleted" {
			deletedCount++
		}
	}
	if deletedCount != 1 {
		t.Fatalf("expected exactly 1 subtask_deleted event, got %d", deletedCount)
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
