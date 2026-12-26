package db

import (
	"path/filepath"
	"testing"
)

func TestDefaultDBPath_EnvOverride(t *testing.T) {
	want := "/custom/data/taskboard.db"
	t.Setenv("TASKBOARD_DB", want)

	got, err := DefaultDBPath()
	if err != nil {
		t.Fatalf("DefaultDBPath() error = %v", err)
	}
	if got != want {
		t.Fatalf("DefaultDBPath() = %q, want %q", got, want)
	}
}

func TestOpenAt_CreatesDirAndMigrates(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "taskboard.db")

	database, err := OpenAt(dbPath)
	if err != nil {
		t.Fatalf("OpenAt(%q) error = %v", dbPath, err)
	}
	defer database.Close()

	for _, table := range []string{"schema_migrations", "projects"} {
		var name string
		err := database.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='table' AND name=?",
			table,
		).Scan(&name)
		if err != nil {
			t.Fatalf("expected table %q to exist: %v", table, err)
		}
	}
}
