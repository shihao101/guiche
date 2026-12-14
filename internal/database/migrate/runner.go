package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	historyTable = "guiche_schema_migrations"
	lockKey      = int64(0x4755494348455631)
)

var migrationNamePattern = regexp.MustCompile("^([0-9]{6})_[a-z0-9_]+\\.up\\.sql$")

type Migration struct {
	Version  string
	Filename string
	SQL      string
	Checksum string
}

type AppliedMigration struct {
	Version  string
	Filename string
	Checksum string
}

// Load reads and validates an ordered, paired set of embedded SQL migrations.
func Load(files fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read migration directory: %w", err)
	}

	migrations := make([]Migration, 0, len(entries))
	versions := make(map[string]struct{})
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		match := migrationNamePattern.FindStringSubmatch(entry.Name())
		if len(match) != 2 {
			return nil, fmt.Errorf("invalid migration filename %q", entry.Name())
		}
		version := match[1]
		if _, exists := versions[version]; exists {
			return nil, fmt.Errorf("duplicate migration version %s", version)
		}
		versions[version] = struct{}{}

		downName := strings.TrimSuffix(entry.Name(), ".up.sql") + ".down.sql"
		if _, err := fs.Stat(files, downName); err != nil {
			return nil, fmt.Errorf("migration %s is missing paired down migration %s: %w", version, downName, err)
		}

		raw, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", version, err)
		}
		if strings.TrimSpace(string(raw)) == "" {
			return nil, fmt.Errorf("migration %s is empty", version)
		}
		checksum := sha256.Sum256(raw)
		migrations = append(migrations, Migration{
			Version:  version,
			Filename: entry.Name(),
			SQL:      string(raw),
			Checksum: hex.EncodeToString(checksum[:]),
		})
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].Version < migrations[j].Version
	})
	for i := 1; i < len(migrations); i++ {
		if migrations[i].Version <= migrations[i-1].Version {
			return nil, fmt.Errorf("migration versions are not strictly increasing at %s", migrations[i].Version)
		}
	}
	if len(migrations) == 0 {
		return nil, errors.New("no up migrations found")
	}
	return migrations, nil
}

// Run applies all pending migrations in lexical version order.
//
// A PostgreSQL advisory lock prevents concurrent processes from changing the
// schema simultaneously. Each migration and its history record are committed
// atomically. Checksums make edits to already-applied migrations fail closed.
func Run(ctx context.Context, pool *pgxpool.Pool, files fs.FS) error {
	if pool == nil {
		return errors.New("migration pool is nil")
	}
	migrations, err := Load(files)
	if err != nil {
		return err
	}

	leased, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer leased.Release()
	conn := leased.Conn()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey); err != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(unlockCtx, "SELECT pg_advisory_unlock($1)", lockKey)
	}()

	if _, err := conn.Exec(ctx, createHistorySQL); err != nil {
		return fmt.Errorf("create migration history table: %w", err)
	}
	applied, err := loadApplied(ctx, conn)
	if err != nil {
		return err
	}
	known := make(map[string]struct{}, len(migrations))
	for _, migration := range migrations {
		known[migration.Version] = struct{}{}
	}
	for version, record := range applied {
		if _, exists := known[version]; !exists {
			return fmt.Errorf("database contains migration %s (%s) absent from this release", version, record.Filename)
		}
	}

	for _, migration := range migrations {
		if record, exists := applied[migration.Version]; exists {
			if record.Filename != migration.Filename || record.Checksum != migration.Checksum {
				return fmt.Errorf(
					"applied migration %s was modified: database checksum %s, release checksum %s",
					migration.Version, record.Checksum, migration.Checksum,
				)
			}
			continue
		}
		if err := applyOne(ctx, conn, migration); err != nil {
			return err
		}
	}
	return nil
}

const createHistorySQL = "CREATE TABLE IF NOT EXISTS guiche_schema_migrations (" +
	"version TEXT PRIMARY KEY, " +
	"filename TEXT NOT NULL UNIQUE, " +
	"checksum TEXT NOT NULL, " +
	"applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), " +
	"execution_ms BIGINT NOT NULL CHECK (execution_ms >= 0))"

func loadApplied(ctx context.Context, conn *pgx.Conn) (map[string]AppliedMigration, error) {
	rows, err := conn.Query(ctx, "SELECT version, filename, checksum FROM "+historyTable+" ORDER BY version")
	if err != nil {
		return nil, fmt.Errorf("query migration history: %w", err)
	}
	defer rows.Close()

	applied := make(map[string]AppliedMigration)
	for rows.Next() {
		var record AppliedMigration
		if err := rows.Scan(&record.Version, &record.Filename, &record.Checksum); err != nil {
			return nil, fmt.Errorf("scan migration history: %w", err)
		}
		applied[record.Version] = record
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate migration history: %w", err)
	}
	return applied, nil
}

func applyOne(ctx context.Context, conn *pgx.Conn, migration Migration) error {
	started := time.Now()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", migration.Version, err)
	}
	committed := false
	defer func() {
		if !committed {
			rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = tx.Rollback(rollbackCtx)
		}
	}()

	// With no bind arguments pgx uses the simple query protocol, which supports
	// the multi-statement SQL files stored in this repository.
	if _, err := tx.Exec(ctx, migration.SQL); err != nil {
		return fmt.Errorf("execute migration %s (%s): %w", migration.Version, migration.Filename, err)
	}
	elapsed := time.Since(started).Milliseconds()
	_, err = tx.Exec(ctx,
		"INSERT INTO "+historyTable+" (version, filename, checksum, execution_ms) VALUES ($1, $2, $3, $4)",
		migration.Version, migration.Filename, migration.Checksum, elapsed,
	)
	if err != nil {
		return fmt.Errorf("record migration %s: %w", migration.Version, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration %s: %w", migration.Version, err)
	}
	committed = true
	return nil
}

// ListApplied reads applied migration metadata for diagnostics.
func ListApplied(ctx context.Context, pool *pgxpool.Pool) ([]AppliedMigration, error) {
	if pool == nil {
		return nil, errors.New("migration pool is nil")
	}
	rows, err := pool.Query(ctx, "SELECT version, filename, checksum FROM "+historyTable+" ORDER BY version")
	if err != nil {
		return nil, fmt.Errorf("query applied migrations: %w", err)
	}
	defer rows.Close()

	result := make([]AppliedMigration, 0)
	for rows.Next() {
		var record AppliedMigration
		if err := rows.Scan(&record.Version, &record.Filename, &record.Checksum); err != nil {
			return nil, fmt.Errorf("scan applied migration: %w", err)
		}
		result = append(result, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate applied migrations: %w", err)
	}
	return result, nil
}

// IsCurrent verifies that all migrations in this release have been applied
// with their original checksums. It does not mutate the database.
func IsCurrent(ctx context.Context, pool *pgxpool.Pool, files fs.FS) (bool, error) {
	expected, err := Load(files)
	if err != nil {
		return false, err
	}
	applied, err := ListApplied(ctx, pool)
	if err != nil {
		return false, err
	}
	if len(expected) != len(applied) {
		return false, nil
	}
	for i := range expected {
		if expected[i].Version != applied[i].Version ||
			expected[i].Filename != applied[i].Filename ||
			expected[i].Checksum != applied[i].Checksum {
			return false, nil
		}
	}
	return true, nil
}
