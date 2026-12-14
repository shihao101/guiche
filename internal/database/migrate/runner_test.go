package migrate

import (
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
	if len(loaded) != 24 {
		t.Fatalf("migration count = %d, want 24", len(loaded))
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
	return []string{
		"000001", "000002", "000003", "000004", "000005",
		"000006", "000007", "000008", "000009", "000010", "000011", "000012", "000013", "000014", "000015", "000016", "000017", "000018", "000019", "000020", "000021", "000022", "000023", "000024",
	}[n-1]
}
