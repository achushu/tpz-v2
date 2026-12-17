package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// Verify rebuilds the current state from the log alone, in a scratch
// database, and compares it with the stored state table by table (design
// §2.1). A difference is returned as ErrStateMismatch wrapped with the first
// table and row that differ. Aside tables are left out.
func (s *Store) Verify(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exchange.RLock()
	defer s.exchange.RUnlock()
	return verify(ctx, s.db, s.model)
}

// Aside runs fn in a write transaction over the aside tables, outside the
// log and the serialised command path's concerns but under the same writer
// lock.
func (s *Store) Aside(ctx context.Context, fn func(tx *sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exchange.RLock()
	defer s.exchange.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// verify is Verify over any store database, used also by Restore before the
// restored location is accepted.
func verify(ctx context.Context, db *sql.DB, model Model) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	scratch, err := sql.Open("sqlite", "file::memory:?_time_format=sqlite")
	if err != nil {
		return err
	}
	defer scratch.Close()
	scratch.SetMaxOpenConns(1)
	stx, err := scratch.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer stx.Rollback()
	for _, stmt := range model.Schema() {
		if _, err := stx.Exec(stmt); err != nil {
			return fmt.Errorf("model schema: %w", err)
		}
	}

	// Replay in batches so that a long log does not sit in memory at once.
	var after int64
	for {
		entries, err := readEntries(tx, after, 1000)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			break
		}
		for _, e := range entries {
			if err := model.Apply(stx, e); err != nil {
				return fmt.Errorf("replaying entry %d (%s): %w", e.Seq, e.Kind, err)
			}
			after = e.Seq
		}
	}

	stored, err := stateTables(tx)
	if err != nil {
		return err
	}
	if a, ok := model.(Aside); ok {
		for _, t := range a.AsideSchema() {
			delete(stored, t.Name)
		}
	}
	rebuilt, err := stateTables(stx)
	if err != nil {
		return err
	}
	if diff := compareTables(stored, rebuilt); diff != "" {
		return fmt.Errorf("%w: %s", ErrStateMismatch, diff)
	}
	return nil
}

// stateTables reads every table the model owns as a sorted set of row texts.
func stateTables(q querier) (map[string][]string, error) {
	rows, err := q.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		if !storeTables[n] {
			names = append(names, n)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	tables := make(map[string][]string, len(names))
	for _, n := range names {
		rs, err := tableRows(q, n)
		if err != nil {
			return nil, err
		}
		tables[n] = rs
	}
	return tables, nil
}

func tableRows(q querier, table string) ([]string, error) {
	rows, err := q.Query(`SELECT * FROM "` + strings.ReplaceAll(table, `"`, `""`) + `"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		var sb strings.Builder
		for i, c := range cols {
			if i > 0 {
				sb.WriteString(", ")
			}
			fmt.Fprintf(&sb, "%s=%s", c, cell(vals[i]))
		}
		out = append(out, sb.String())
	}
	sort.Strings(out)
	return out, rows.Err()
}

func cell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return fmt.Sprintf("%q", string(x))
	case string:
		return fmt.Sprintf("%q", x)
	default:
		return fmt.Sprintf("%v", x)
	}
}

// compareTables returns "" when the two sets of tables are identical, or a
// description of the first difference.
func compareTables(stored, rebuilt map[string][]string) string {
	names := map[string]bool{}
	for n := range stored {
		names[n] = true
	}
	for n := range rebuilt {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		a, okA := stored[n]
		b, okB := rebuilt[n]
		switch {
		case !okA:
			return fmt.Sprintf("table %s is missing from the stored state", n)
		case !okB:
			return fmt.Sprintf("table %s is missing from the rebuilt state", n)
		}
		for i := 0; i < len(a) || i < len(b); i++ {
			switch {
			case i >= len(a):
				return fmt.Sprintf("table %s: rebuilt state has an extra row {%s}", n, b[i])
			case i >= len(b):
				return fmt.Sprintf("table %s: stored state has an extra row {%s}", n, a[i])
			case a[i] != b[i]:
				return fmt.Sprintf("table %s: stored row {%s} differs from rebuilt row {%s}", n, a[i], b[i])
			}
		}
	}
	return ""
}
