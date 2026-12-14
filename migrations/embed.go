// Package migrations embeds the immutable PostgreSQL schema migrations.
package migrations

import "embed"

// Files contains paired .up.sql and .down.sql migration files.
//
//go:embed *.up.sql *.down.sql
var Files embed.FS
