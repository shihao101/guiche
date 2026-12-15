package project

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

)

func TestStorageManagerCreatesInitializedProjectAndRemovesByIdentity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	manager, err := NewStorageManager([]string{root})
	if err != nil {
		t.Fatalf("create storage manager: %v", err)
	}

	customParent := filepath.Join(root, "customer-a")
	if err := os.Mkdir(customParent, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(customParent, "assessment-one")
	identity, err := manager.Create("project-123", "Assessment One", "authorized test project", target, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("create project storage: %v", err)
	}
	if identity.RootPath != target || identity.Device == 0 || identity.Inode == 0 {
		t.Fatalf("unexpected storage identity: %+v", identity)
	}
	for _, child := range []string{
		"conversations", "reports", "evidence", "artifacts",
		"attachments", "execution", "knowledge", ".staging",
	} {
		info, err := os.Stat(filepath.Join(target, child))
		if err != nil || !info.IsDir() {
			t.Errorf("project directory %q missing or not a directory: %v", child, err)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(target, "project.json"))
	if err != nil || len(manifest) == 0 {
		t.Fatalf("project manifest missing: %v", err)
	}
	info, err := os.Stat(filepath.Join(target, "project.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("project manifest mode = %o, want 600", info.Mode().Perm())
	}

	if err := manager.Remove(identity); err != nil {
		t.Fatalf("remove project storage: %v", err)
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("project directory still exists after cleanup: %v", err)
	}
}

func TestStorageManagerRejectsPathTraversalAndSymlinkEscape(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	outside := t.TempDir()
	manager, err := NewStorageManager([]string{root})
	if err != nil {
		t.Fatal(err)
	}

	traversal := filepath.Join(root, "..", "outside-project")
	if _, err := manager.Create("project-escape", "Escape", "", traversal, time.Now().UTC().Format(time.RFC3339Nano)); !errors.Is(err, ErrInvalidStoragePath) {
		t.Fatalf("path traversal error = %v, want ErrInvalidStoragePath", err)
	}

	link := filepath.Join(root, "outside-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	symlinkTarget := filepath.Join(link, "escaped-project")
	if _, err := manager.Create("project-link", "Link Escape", "", symlinkTarget, time.Now().UTC().Format(time.RFC3339Nano)); !errors.Is(err, ErrInvalidStoragePath) {
		t.Fatalf("symlink escape error = %v, want ErrInvalidStoragePath", err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "escaped-project")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("symlink target unexpectedly created outside allowed root: %v", err)
	}
}

func TestStorageManagerRefusesToDeleteReplacedDirectory(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	manager, err := NewStorageManager([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "project-a")
	identity, err := manager.Create("project-a", "Project A", "", target, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(root, "original")
	if err := os.Rename(target, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := manager.Remove(identity); !errors.Is(err, ErrInvalidStoragePath) {
		t.Fatalf("remove replaced directory error = %v, want ErrInvalidStoragePath", err)
	}
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("original project directory was removed: %v", err)
	}
}


func TestStorageManagerWriteReadAndRejectsUnsafeKeys(t *testing.T) {
	root := t.TempDir()
	manager, err := NewStorageManager([]string{root})
	if err != nil { t.Fatal(err) }
	identity, err := manager.Create("project-report-test", "Report Test", "", "", "2026-12-15T00:00:00Z")
	if err != nil { t.Fatal(err) }
	key := "reports/report-1/versions/version-1/report.md"
	content := []byte("# 鬼車报告\n\n内容已固定。\n")
	if err := manager.WriteAtomic(identity, key, content); err != nil { t.Fatal(err) }
	got, err := manager.ReadFile(identity, key, 1024)
	if err != nil { t.Fatal(err) }
	if string(got) != string(content) { t.Fatalf("read content = %q, want %q", got, content) }
	if err := manager.WriteAtomic(identity, key, content); !errors.Is(err, ErrStorageFileExists) {
		t.Fatalf("duplicate write error = %v, want ErrStorageFileExists", err)
	}
	if _, err := manager.ReadFile(identity, key, 2); !errors.Is(err, ErrStorageFileTooLarge) {
		t.Fatalf("oversized read error = %v, want ErrStorageFileTooLarge", err)
	}
	for _, unsafe := range []string{"../escape", "/absolute/path", "reports/../escape", "reports\\..\\escape"} {
		if err := manager.WriteAtomic(identity, unsafe, content); !errors.Is(err, ErrInvalidStoragePath) {
			t.Fatalf("unsafe key %q error = %v, want ErrInvalidStoragePath", unsafe, err)
		}
	}
}

func TestStorageManagerRejectsSymlinkedArtifactDirectory(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	manager, err := NewStorageManager([]string{root})
	if err != nil { t.Fatal(err) }
	identity, err := manager.Create("project-symlink-test", "Symlink Test", "", "", "2026-12-15T00:00:00Z")
	if err != nil { t.Fatal(err) }
	if err := os.Remove(filepath.Join(identity.RootPath, "reports")); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(identity.RootPath, "reports")); err != nil { t.Fatal(err) }
	if err := manager.WriteAtomic(identity, "reports/report-1/file.md", []byte("no")); !errors.Is(err, ErrInvalidStoragePath) {
		t.Fatalf("symlinked reports directory error = %v, want ErrInvalidStoragePath", err)
	}
}
