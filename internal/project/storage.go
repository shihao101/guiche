package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var (
	ErrInvalidStoragePath = errors.New("invalid project storage path")
	ErrStoragePathExists  = errors.New("project storage path already exists")
)

type StorageManager struct {
	allowedRoots []string
}

type StorageIdentity struct {
	RootPath string
	Device   uint64
	Inode    uint64
}

type projectManifest struct {
	ProjectID   string `json:"project_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
}

func NewStorageManager(allowedRoots []string) (*StorageManager, error) {
	if len(allowedRoots) == 0 {
		return nil, errors.New("at least one project storage root is required")
	}
	canonicalRoots := make([]string, 0, len(allowedRoots))
	for _, root := range allowedRoots {
		if strings.TrimSpace(root) == "" {
			return nil, errors.New("project storage root must not be empty")
		}
		absolute, err := filepath.Abs(filepath.Clean(root))
		if err != nil {
			return nil, fmt.Errorf("resolve project storage root: %w", err)
		}
		if err := os.MkdirAll(absolute, 0o700); err != nil {
			return nil, fmt.Errorf("create project storage root: %w", err)
		}
		canonical, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			return nil, fmt.Errorf("canonicalize project storage root: %w", err)
		}
		info, err := os.Lstat(canonical)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("project storage root must be a real directory")
		}
		canonicalRoots = append(canonicalRoots, canonical)
	}
	return &StorageManager{allowedRoots: deduplicatePaths(canonicalRoots)}, nil
}

func (m *StorageManager) Create(projectID, name, description, requestedPath, createdAt string) (StorageIdentity, error) {
	if m == nil || projectID == "" || strings.TrimSpace(name) == "" {
		return StorageIdentity{}, errors.New("project storage manager and project metadata are required")
	}
	target, err := m.resolveTarget(projectID, requestedPath)
	if err != nil {
		return StorageIdentity{}, err
	}
	if err := os.Mkdir(target, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return StorageIdentity{}, ErrStoragePathExists
		}
		return StorageIdentity{}, fmt.Errorf("create project directory: %w", err)
	}

	identity, err := identifyDirectory(target)
	if err != nil {
		_ = os.RemoveAll(target)
		return StorageIdentity{}, err
	}
	for _, child := range []string{
		"conversations", "reports", "evidence", "artifacts",
		"attachments", "execution", "knowledge", ".staging",
	} {
		if err := os.Mkdir(filepath.Join(target, child), 0o700); err != nil {
			_ = m.Remove(identity)
			return StorageIdentity{}, fmt.Errorf("initialize project directory %q: %w", child, err)
		}
	}
	manifest, err := json.MarshalIndent(projectManifest{
		ProjectID: projectID, Name: name, Description: description, CreatedAt: createdAt,
	}, "", "  ")
	if err != nil {
		_ = m.Remove(identity)
		return StorageIdentity{}, fmt.Errorf("encode project manifest: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(target, "project.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		_ = m.Remove(identity)
		return StorageIdentity{}, fmt.Errorf("create project manifest: %w", err)
	}
	if _, err := file.Write(append(manifest, '\n')); err != nil {
		_ = file.Close()
		_ = m.Remove(identity)
		return StorageIdentity{}, fmt.Errorf("write project manifest: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = m.Remove(identity)
		return StorageIdentity{}, fmt.Errorf("sync project manifest: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = m.Remove(identity)
		return StorageIdentity{}, fmt.Errorf("close project manifest: %w", err)
	}
	directory, err := os.Open(target)
	if err != nil {
		_ = m.Remove(identity)
		return StorageIdentity{}, fmt.Errorf("open project directory for sync: %w", err)
	}
	if err := directory.Sync(); err != nil {
		_ = directory.Close()
		_ = m.Remove(identity)
		return StorageIdentity{}, fmt.Errorf("sync project directory: %w", err)
	}
	if err := directory.Close(); err != nil {
		_ = m.Remove(identity)
		return StorageIdentity{}, fmt.Errorf("close synced project directory: %w", err)
	}
	return identity, nil
}

func (m *StorageManager) Remove(identity StorageIdentity) error {
	if m == nil || identity.RootPath == "" || identity.Inode == 0 {
		return ErrInvalidStoragePath
	}
	target, err := filepath.Abs(filepath.Clean(identity.RootPath))
	if err != nil || !m.isWithinAllowedRoot(target) {
		return ErrInvalidStoragePath
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		return ErrInvalidStoragePath
	}
	canonicalTarget := filepath.Join(parent, filepath.Base(target))
	if canonicalTarget != target || !m.isWithinAllowedRoot(canonicalTarget) {
		return ErrInvalidStoragePath
	}
	current, err := identifyDirectory(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if current.Device != identity.Device || current.Inode != identity.Inode {
		return ErrInvalidStoragePath
	}
	return os.RemoveAll(target)
}

func (m *StorageManager) resolveTarget(projectID, requestedPath string) (string, error) {
	var target string
	if strings.TrimSpace(requestedPath) == "" {
		target = filepath.Join(m.allowedRoots[0], projectID)
	} else {
		absolute, err := filepath.Abs(filepath.Clean(strings.TrimSpace(requestedPath)))
		if err != nil {
			return "", ErrInvalidStoragePath
		}
		target = absolute
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		return "", fmt.Errorf("%w: parent directory must exist and be accessible", ErrInvalidStoragePath)
	}
	target = filepath.Join(parent, filepath.Base(target))
	if !m.isWithinAllowedRoot(target) || target == string(filepath.Separator) {
		return "", ErrInvalidStoragePath
	}
	if _, err := os.Lstat(target); err == nil {
		return "", ErrStoragePathExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w: %v", ErrInvalidStoragePath, err)
	}
	return target, nil
}

func (m *StorageManager) isWithinAllowedRoot(target string) bool {
	for _, root := range m.allowedRoots {
		relative, err := filepath.Rel(root, target)
		if err == nil && relative != "." && relative != ".." &&
			!strings.HasPrefix(relative, ".."+string(filepath.Separator)) &&
			!filepath.IsAbs(relative) {
			return true
		}
	}
	return false
}

func identifyDirectory(path string) (StorageIdentity, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return StorageIdentity{}, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return StorageIdentity{}, ErrInvalidStoragePath
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Ino == 0 {
		return StorageIdentity{}, errors.New("filesystem does not expose stable directory identity")
	}
	return StorageIdentity{
		RootPath: path,
		Device:   uint64(stat.Dev),
		Inode:    uint64(stat.Ino),
	}, nil
}

func deduplicatePaths(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	result := make([]string, 0, len(paths))
	for _, path := range paths {
		if _, exists := seen[path]; exists {
			continue
		}
		seen[path] = struct{}{}
		result = append(result, path)
	}
	return result
}
