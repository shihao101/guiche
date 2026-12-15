package migrate

import (
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/shihao101/guiche/migrations"
)

func TestLoadEmbeddedMigrations(t *testing.T) {
	t.Parallel()

	loaded, err := Load(migrations.Files)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded) != 30 {
		t.Fatalf("migration count = %d, want 30", len(loaded))
	}
	for i, migration := range loaded {
		if migration.Version != expectedVersion(i+1) {
			t.Fatalf("migration[%d].Version = %q", i, migration.Version)
		}
		if migration.Checksum == "" || len(migration.Checksum) != 64 {
			t.Fatalf("migration %s has invalid SHA-256 checksum", migration.Version)
		}
		if migration.SQL == "" {
			t.Fatalf("migration %s SQL is empty", migration.Version)
		}
	}
}

func TestLoadRejectsMissingDownMigration(t *testing.T) {
	t.Parallel()
	_, err := Load(fstest.MapFS{
		"000001_example.up.sql": {Data: []byte("SELECT 1;")},
	})
	if err == nil {
		t.Fatal("expected missing down migration error")
	}
}

func TestLoadRejectsInvalidFilename(t *testing.T) {
	t.Parallel()
	_, err := Load(fstest.MapFS{
		"1_example.up.sql":   {Data: []byte("SELECT 1;")},
		"1_example.down.sql": {Data: []byte("SELECT 1;")},
	})
	if err == nil {
		t.Fatal("expected invalid migration filename error")
	}
}

func expectedVersion(n int) string {
	return fmt.Sprintf("%06d", n)
}
