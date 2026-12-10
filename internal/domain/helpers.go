package domain

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"tpz/internal/engine"
	"tpz/internal/orderkey"
	"tpz/internal/ruleset"
)

// Place says where a created or moved record goes in its order: after or
// before a sibling, by server identifier or by record key, or at the end
// when nothing is given. The server turns it into an order key at Prepare;
// the key, not the hint, is what Apply uses.
type Place struct {
	After     string `json:"after,omitempty"`
	Before    string `json:"before,omitempty"`
	AfterKey  string `json:"after_key,omitempty"`
	BeforeKey string `json:"before_key,omitempty"`
}

// resolveSiblings turns record-key hints into identifiers.
func (pl *Place) resolve(p *prep, table, field string) error {
	if pl == nil {
		return nil
	}
	var err error
	if pl.After == "" && pl.AfterKey != "" {
		if pl.After, err = resolve(p, table, "", pl.AfterKey, field+".after_key"); err != nil {
			return err
		}
	}
	if pl.Before == "" && pl.BeforeKey != "" {
		if pl.Before, err = resolve(p, table, "", pl.BeforeKey, field+".before_key"); err != nil {
			return err
		}
	}
	return nil
}

// placement computes the order key for a record among siblings. scope is a
// WHERE clause selecting the siblings (with args); exclude is the record's
// own id when it is being moved.
func placement(p *prep, table, scope string, args []any, exclude string, place *Place, field string) (string, error) {
	if err := place.resolve(p, table, field); err != nil {
		return "", err
	}
	rows, err := p.tx.Query("SELECT id, ord FROM "+table+" WHERE "+scope+" ORDER BY ord", args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type sib struct{ id, ord string }
	var sibs []sib
	for rows.Next() {
		var s sib
		if err := rows.Scan(&s.id, &s.ord); err != nil {
			return "", err
		}
		if s.id != exclude {
			sibs = append(sibs, s)
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	find := func(id string) int {
		for i, s := range sibs {
			if s.id == id {
				return i
			}
		}
		return -1
	}
	if place == nil {
		place = &Place{}
	}
	switch {
	case place.After != "":
		i := find(place.After)
		if i < 0 {
			return "", reject(CodeNotFound, field+".after", "no such record to place after")
		}
		next := ""
		if i+1 < len(sibs) {
			next = sibs[i+1].ord
		}
		return orderkey.Between(sibs[i].ord, next), nil
	case place.Before != "":
		i := find(place.Before)
		if i < 0 {
			return "", reject(CodeNotFound, field+".before", "no such record to place before")
		}
		prev := ""
		if i > 0 {
			prev = sibs[i-1].ord
		}
		return orderkey.Between(prev, sibs[i].ord), nil
	}
	last := ""
	if len(sibs) > 0 {
		last = sibs[len(sibs)-1].ord
	}
	return orderkey.Between(last, ""), nil
}

// resolve turns a reference given as a server identifier or a record key
// into the identifier (design §8.3: files and imports refer by key). The
// identifier wins when both are given.
func resolve(p *prep, table, id, key, field string) (string, error) {
	if id != "" {
		return id, nil
	}
	if key == "" {
		return "", reject(CodeInvalid, field, "%s is required", field)
	}
	found, err := IDByKey(p.tx, table, key)
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", reject(CodeNotFound, field, "no %s with record key %q", singular(table), key)
	}
	return found, nil
}

// requireCompetition rejects entity commands until the competition exists.
func requireCompetition(p *prep) error {
	c, err := GetCompetition(p.tx)
	if err != nil {
		return err
	}
	if c == nil {
		return reject(CodeWrongState, "", "create the competition first")
	}
	return nil
}

// assignKey returns the record key to use: the given one, checked unique for
// its table, or a server-assigned one (design §8.3).
func assignKey(p *prep, table, given, exclude string) (string, error) {
	if given != "" {
		if err := keyFree(p, table, given, exclude); err != nil {
			return "", err
		}
		return given, nil
	}
	for {
		key := "tpz-" + p.newID()
		if err := keyFree(p, table, key, ""); err == nil {
			return key, nil
		} else if _, ok := IsRejection(err); !ok {
			return "", err
		}
	}
}

func keyFree(p *prep, table, key, exclude string) error {
	if strings.TrimSpace(key) != key || key == "" {
		return reject(CodeInvalid, "key", "a record key is text without surrounding spaces")
	}
	var id string
	err := p.tx.QueryRow("SELECT id FROM "+table+" WHERE key=?", key).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	case id == exclude:
		return nil
	}
	return reject(CodeDuplicate, "key", "record key %q is already used by another %s", key, singular(table))
}

func singular(table string) string {
	switch table {
	case "entries":
		return "entry"
	default:
		return strings.TrimSuffix(table, "s")
	}
}

// checkLabel rejects a category value that is not a defined label (2.9). An
// empty value means "not set".
func checkLabel(p *prep, category, value, field string) error {
	if value == "" {
		return nil
	}
	var n int
	if err := p.tx.QueryRow("SELECT count(*) FROM labels WHERE category=? AND value=?", category, value).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return reject(CodeInvalid, field, "%q is not one of the competition's %s labels", value, category)
	}
	return nil
}

func checkLabels(p *prep, labels map[string]string, field string) error {
	for _, c := range slices.Sorted(maps.Keys(labels)) {
		if !isCategory(c) {
			return reject(CodeInvalid, field, "%q is not a label category (%s)", c, strings.Join(Categories, ", "))
		}
		if err := checkLabel(p, c, labels[c], field+"."+c); err != nil {
			return err
		}
	}
	return nil
}

// checkStyle rejects a style the ruleset groups do not know, when the ruleset
// has style groups at all; a ruleset without them takes any style text.
func checkStyle(def *ruleset.Definition, style, field string) error {
	if style == "" || len(def.StyleGroups) == 0 || def.StyleGroupOf(style) != "" {
		return nil
	}
	return reject(CodeInvalid, field, "ruleset %s v%d has no style %q", def.ID, def.Version, style)
}

// checkPairing resolves the per-event pairing switch (23.13, 23.14): on by
// default where the ruleset allows pairing, never on where it does not.
func checkPairing(def *ruleset.Definition, allowed *bool, field string) (bool, error) {
	if allowed == nil {
		return def.Pairing, nil
	}
	if *allowed && !def.Pairing {
		return false, reject(CodeInvalid, field, "ruleset %s v%d does not allow paired routines", def.ID, def.Version)
	}
	return *allowed, nil
}

// checkDeclared validates declared content for form and code existence under
// a ruleset and the event's style (2.10). nil or empty means none declared,
// which is allowed: the sheet may arrive later.
func checkDeclared(def *ruleset.Definition, style string, declared []string, field string) error {
	if len(declared) == 0 {
		return nil
	}
	if def.Declared == nil {
		return reject(CodeRuleset, field, "ruleset %s v%d takes no declared content", def.ID, def.Version)
	}
	if _, err := engine.ParseDeclaration(def, def.StyleGroupOf(style), declared); err != nil {
		return reject(CodeRuleset, field, "%v", err)
	}
	return nil
}

// checkEntriesDeclared re-validates every entry of an event under a ruleset
// and style, for ruleset or style changes.
func checkEntriesDeclared(p *prep, eventID string, def *ruleset.Definition, style string) error {
	entries, err := ListEntries(p.tx, eventID)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := checkDeclared(def, style, e.Declared, "declared"); err != nil {
			r, _ := IsRejection(err)
			return reject(r.Code, r.Field, "entry %s: %s", e.Key, r.Message)
		}
	}
	return nil
}

func nonEmpty(value, field string) error {
	if strings.TrimSpace(value) == "" {
		return reject(CodeInvalid, field, "%s is required", field)
	}
	return nil
}

func oneOf(value, field string, allowed ...string) error {
	for _, a := range allowed {
		if value == a {
			return nil
		}
	}
	return reject(CodeInvalid, field, "%s must be one of %s", field, strings.Join(allowed, ", "))
}

func count(q DB, query string, args ...any) (int, error) {
	var n int
	err := q.QueryRow(query, args...).Scan(&n)
	return n, err
}

func exec(tx *sql.Tx, query string, args ...any) error {
	_, err := tx.Exec(query, args...)
	if err != nil {
		return fmt.Errorf("%s: %w", strings.Fields(query)[0], err)
	}
	return nil
}
