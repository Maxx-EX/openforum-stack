package store

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/migrations"
)

// schemaMigration records which SQL files already ran, so a restart is a no-op
// and a half-failed release is obvious from the table.
type schemaMigration struct {
	Version   string    `gorm:"primaryKey;size:128"`
	Checksum  string    `gorm:"size:64"`
	AppliedAt time.Time `gorm:"index"`
	Duration  int64     `gorm:"comment:milliseconds"` // ms
	Err       string    `gorm:"size:255"`
}

func (schemaMigration) TableName() string { return "schema_migrations" }

// MigrationResult is returned by the CLI so operators can see what happened.
type MigrationResult struct {
	Applied []string
	Skipped []string
	Failed  string
}

// RunMigrations applies the embedded SQL that AutoMigrate cannot express.
//
// Ordering and safety rules:
//   - files run in filename order, one transaction each;
//   - a file suffixed _postgres / _sqlite only runs on that dialect;
//   - an already recorded file is skipped unless its checksum changed, which is
//     treated as an error (migrations are immutable once shipped);
//   - statements are split on top-level semicolons, so `$$ … $$` bodies survive.
func (s *Store) RunMigrations(ctx context.Context) (MigrationResult, error) {
	var res MigrationResult
	if !s.cfg.DB.AutoMigrate {
		return res, nil
	}
	if err := s.DB.WithContext(ctx).AutoMigrate(&schemaMigration{}); err != nil {
		return res, fmt.Errorf("ensure schema_migrations: %w", err)
	}

	files, err := migrationFiles(s.Driver)
	if err != nil {
		return res, err
	}

	var done []schemaMigration
	if err := s.DB.WithContext(ctx).Find(&done).Error; err != nil {
		return res, err
	}
	seen := make(map[string]schemaMigration, len(done))
	for _, d := range done {
		seen[d.Version] = d
	}

	for _, name := range files {
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return res, fmt.Errorf("read migration %s: %w", name, err)
		}
		sum := checksum(body)
		if prev, ok := seen[name]; ok {
			if prev.Checksum != sum {
				return res, fmt.Errorf("migration %s changed after being applied (shipped migrations are immutable)", name)
			}
			res.Skipped = append(res.Skipped, name)
			continue
		}

		start := time.Now()
		err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			for _, stmt := range SplitStatements(string(body)) {
				if err := tx.Exec(stmt).Error; err != nil {
					return fmt.Errorf("%s: %w", firstLine(stmt), err)
				}
			}
			return tx.Create(&schemaMigration{
				Version: name, Checksum: sum, AppliedAt: time.Now(),
				Duration: time.Since(start).Milliseconds(),
			}).Error
		})
		if err != nil {
			res.Failed = name
			return res, fmt.Errorf("apply %s: %w", name, err)
		}
		res.Applied = append(res.Applied, name)
	}
	return res, nil
}

// migrationFiles lists applicable SQL files, ordered.
func migrationFiles(driver string) ([]string, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		if strings.HasSuffix(name, "_postgres.sql") && driver != "postgres" {
			continue
		}
		if strings.HasSuffix(name, "_sqlite.sql") && driver != "sqlite" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// SplitStatements breaks a migration file into executable statements.
// It respects single/double quotes, line comments and PostgreSQL dollar-quoted
// blocks ($$ … $$, $tag$ … $tag$) so function bodies are not torn apart.
func SplitStatements(sql string) []string {
	var out []string
	var buf strings.Builder
	runes := []rune(sql)
	var quote rune
	var dollarTag string
	inDollar := false
	lineComment := false

	flush := func() {
		stmt := strings.TrimSpace(buf.String())
		// A block that is nothing but comments is not a statement.
		if stmt == "" || onlyComments(stmt) {
			buf.Reset()
			return
		}
		out = append(out, stmt)
		buf.Reset()
	}

	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case lineComment:
			buf.WriteRune(c)
			if c == '\n' {
				lineComment = false
			}
		case inDollar:
			if c == '$' {
				end := "$" + dollarTag + "$"
				if strings.HasPrefix(string(runes[i:]), end) {
					buf.WriteString(end)
					i += len(end) - 1
					inDollar = false
					dollarTag = ""
					continue
				}
			}
			buf.WriteRune(c)
		case quote != 0:
			buf.WriteRune(c)
			if c == quote {
				// doubled quotes escape themselves ('')
				if i+1 < len(runes) && runes[i+1] == quote {
					buf.WriteRune(runes[i+1])
					i++
					continue
				}
				quote = 0
			}
		case c == '-' && i+1 < len(runes) && runes[i+1] == '-':
			lineComment = true
			buf.WriteString("--")
			i++
		case c == '\'' || c == '"':
			quote = c
			buf.WriteRune(c)
		case c == '$':
			// try to read a dollar tag: $tag$ or $$
			j := i + 1
			for j < len(runes) && (runes[j] == '_' || runes[j] >= 'a' && runes[j] <= 'z' ||
				runes[j] >= 'A' && runes[j] <= 'Z' || runes[j] >= '0' && runes[j] <= '9') {
				j++
			}
			if j < len(runes) && runes[j] == '$' {
				dollarTag = string(runes[i+1 : j])
				inDollar = true
				buf.WriteString(string(runes[i : j+1]))
				i = j
			} else {
				buf.WriteRune(c)
			}
		case c == ';':
			flush()
		default:
			buf.WriteRune(c)
		}
	}
	flush()
	return out
}

// onlyComments reports whether a fragment contains no executable text.
func onlyComments(stmt string) bool {
	for _, line := range strings.Split(stmt, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		return false
	}
	return true
}

func checksum(b []byte) string {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for _, c := range b {
		h ^= uint64(c)
		h *= prime64
	}
	return fmt.Sprintf("%016x", h)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 80 {
		s = s[:80] + "…"
	}
	return strings.TrimSpace(s)
}
