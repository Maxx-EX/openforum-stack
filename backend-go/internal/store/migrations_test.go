package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openforum/openforum/backend-go/internal/config"
)

func TestSplitStatements(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"single", "SELECT 1;", 1},
		{"no trailing semicolon", "SELECT 1", 1},
		{"two", "SELECT 1; SELECT 2;", 2},
		{"comment only", "-- nothing here\n", 0},
		{"semicolon in string", "INSERT INTO t VALUES ('a;b'); SELECT 1;", 2},
		{"line comment with semicolon", "SELECT 1; -- a;b\nSELECT 2;", 2},
		{"dollar body", "CREATE FUNCTION f() RETURNS trigger AS $$\nBEGIN\n  RAISE EXCEPTION 'x;y';\nEND;\n$$ LANGUAGE plpgsql; SELECT 1;", 2},
		{"tagged dollar body", "DO $tag$ BEGIN PERFORM 1; END; $tag$; SELECT 2;", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := SplitStatements(c.in)
			if len(got) != c.want {
				t.Fatalf("want %d statements, got %d: %#v", c.want, len(got), got)
			}
			for _, s := range got {
				if strings.HasSuffix(strings.TrimSpace(s), ";") {
					t.Fatalf("statement keeps trailing semicolon: %q", s)
				}
			}
		})
	}
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("OF_DB_DRIVER", "sqlite")
	t.Setenv("OF_APP_DATA_DIR", filepath.Join(dir, "data"))
	t.Setenv("OF_APP_ENV", "test")
	t.Setenv("OF_SECURITY_SECRET", "test-secret-0123456789abcdef0123456789")
	t.Setenv("OF_JWT_KEY_DIR", filepath.Join(dir, "keys"))
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestMigrationsAreIdempotentOnSQLite(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	// Migrate() already runs the SQL set, so the first explicit call must be a
	// no-op that reports what is present.
	res, err := st.RunMigrations(ctx)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	if len(res.Applied) != 0 {
		t.Fatalf("migrations should already be applied by Migrate(), got %v", res.Applied)
	}
	if len(res.Skipped) == 0 {
		t.Fatal("expected recorded sqlite migrations")
	}
	for _, name := range res.Skipped {
		if strings.HasSuffix(name, "_postgres.sql") {
			t.Fatalf("postgres migration recorded on sqlite: %s", name)
		}
	}

	second, err := st.RunMigrations(ctx)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(second.Applied) != 0 {
		t.Fatalf("second run should apply nothing, applied %v", second.Applied)
	}

	// The bookkeeping table must be visible to operators.
	var count int64
	if err := st.DB.Table("schema_migrations").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("schema_migrations is empty")
	}
	if count != int64(len(res.Skipped)) {
		t.Fatalf("recorded %d migrations, reported %d", count, len(res.Skipped))
	}
}

func TestMigrationFilesOrderedAndFiltered(t *testing.T) {
	files, err := migrationFiles("postgres")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(files); i++ {
		if files[i-1] > files[i] {
			t.Fatalf("files not sorted: %v", files)
		}
	}
	var hasPg, hasLite bool
	for _, f := range files {
		if strings.HasSuffix(f, "_sqlite.sql") {
			t.Fatal("sqlite migration included in postgres set")
		}
		hasPg = hasPg || strings.HasSuffix(f, "_postgres.sql")
	}
	lite, err := migrationFiles("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range lite {
		if strings.HasSuffix(f, "_postgres.sql") {
			t.Fatal("postgres migration included in sqlite set")
		}
		hasLite = hasLite || strings.HasSuffix(f, "_sqlite.sql")
	}
	if !hasPg || !hasLite {
		t.Fatalf("expected dialect-specific files, pg=%v lite=%v", hasPg, hasLite)
	}
}
