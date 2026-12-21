package resource

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

var tableRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// SQL keeps resources in a table (path, data, version, updated_at).
// Works with PostgreSQL and SQLite (upsert via ON CONFLICT). The concrete
// database/sql driver is imported by the application, not here.
type SQL struct {
	db       *sql.DB
	table    string
	postgres bool
}

// NewSQL keeps the resources in the table of db ("camus_resources" if table is empty).
func NewSQL(db *sql.DB, table string, postgres bool) (*SQL, error) {
	if table == "" {
		table = "camus_resources"
	}
	if !tableRe.MatchString(table) {
		return nil, fmt.Errorf("invalid table name %q", table)
	}
	return &SQL{db: db, table: table, postgres: postgres}, nil
}

func (s *SQL) ph(n int) string {
	if s.postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

// EnsureSchema creates the table if it does not exist.
func (s *SQL) EnsureSchema(ctx context.Context) error {
	blob := "BLOB"
	if s.postgres {
		blob = "BYTEA"
	}
	_, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS %s (`+
			`path TEXT PRIMARY KEY, data %s NOT NULL, version TEXT NOT NULL, updated_at TIMESTAMP NOT NULL)`,
		s.table,
		blob,
	))
	return err
}

// Get reads a file.
func (s *SQL) Get(ctx context.Context, resourcePath string) (*Resource, error) {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return nil, err
	}
	var (
		data    []byte
		version string
		mod     time.Time
	)
	err = s.db.QueryRowContext(ctx,
		fmt.Sprintf("SELECT data, version, updated_at FROM %s WHERE path = %s", s.table, s.ph(1)), resourcePath).
		Scan(&data, &version, &mod)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &Resource{Path: resourcePath, Data: data, Version: version, ModTime: mod}, nil
}

// Exists reports whether a file exists.
func (s *SQL) Exists(ctx context.Context, resourcePath string) (bool, error) {
	_, err := s.Get(ctx, resourcePath)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

var likeEsc = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// List lists a directory.
func (s *SQL) List(ctx context.Context, dir string) ([]Entry, error) {
	dir, err := Clean(dir)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	rows, err := s.db.QueryContext(ctx,
		fmt.Sprintf(`SELECT path FROM %s WHERE path LIKE %s ESCAPE '\'`, s.table, s.ph(1)),
		likeEsc.Replace(prefix)+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]Entry{}
	for rows.Next() {
		var resourcePath string
		if err := rows.Scan(&resourcePath); err != nil {
			return nil, err
		}
		name, _, nested := strings.Cut(resourcePath[len(prefix):], "/")
		seen[name] = Entry{Name: name, IsDir: nested}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(seen) == 0 && dir != "/" {
		return nil, ErrNotFound
	}
	out := make([]Entry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Put writes a file.
func (s *SQL) Put(ctx context.Context, resourcePath string, data []byte) error {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return err
	}
	checksum := sha256.Sum256(data)
	_, err = s.db.ExecContext(ctx, fmt.Sprintf(
		`INSERT INTO %s (path, data, version, updated_at) VALUES (%s, %s, %s, %s)
		 ON CONFLICT (path) DO UPDATE SET
		 data = excluded.data, version = excluded.version, updated_at = excluded.updated_at`,
		s.table, s.ph(1), s.ph(2), s.ph(3), s.ph(4)),
		resourcePath, data, hex.EncodeToString(checksum[:8]), time.Now().UTC())
	return err
}

// Delete deletes a file.
func (s *SQL) Delete(ctx context.Context, resourcePath string) error {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE path = %s", s.table, s.ph(1)), resourcePath)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
