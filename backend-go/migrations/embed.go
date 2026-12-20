// Package migrations embeds the hand-written SQL that AutoMigrate cannot express:
// extensions, generated columns, partial indexes and audit immutability triggers.
//
// Files live next to this file and are applied in filename order. A suffix tells
// the runner which dialect a file targets:
//
//	0001_extensions_postgres.sql   → only PostgreSQL
//	0005_indexes_sqlite.sql        → only SQLite
//	0003_something.sql             → every dialect
package migrations

import "embed"

// FS holds every *.sql migration shipped with the binary.
//
//go:embed *.sql
var FS embed.FS
