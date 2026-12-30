package domain

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"tpz/internal/catalog"
	"tpz/internal/ruleset"
)

func init() {
	register("competition.create", func() Command { return &CompetitionCreate{} })
	register("competition.update", func() Command { return &CompetitionUpdate{} })
	register("labels.set", func() Command { return &LabelsSet{} })
	register("ring.create", func() Command { return &RingCreate{} })
	register("ring.update", func() Command { return &RingUpdate{} })
	register("competitor.create", func() Command { return &CompetitorCreate{} })
	register("competitor.update", func() Command { return &CompetitorUpdate{} })
	register("event.create", func() Command { return &EventCreate{} })
	register("event.update", func() Command { return &EventUpdate{} })
	register("entry.create", func() Command { return &EntryCreate{} })
	register("entry.update", func() Command { return &EntryUpdate{} })
	register("ruleset.add", func() Command { return &RulesetAdd{} })
}

// Confirmed is the value of a command's confirm field once the organizer has
// accepted the stated effect (3.6, 13.6).
const Confirmed = "confirmed"

// ---- competition ----

// CompetitionCreate creates the competition (2.1). Rings are created by
// RingCreate commands in the same submission.
type CompetitionCreate struct {
	Name     string   `json:"name"`
	Theme    string   `json:"theme"`
	Settings Settings `json:"settings"`
}

func (c *CompetitionCreate) Kind() string   { return "competition.create" }
func (c *CompetitionCreate) Target() string { return "competition" }

func (c *CompetitionCreate) prepare(p *prep) error {
	existing, err := GetCompetition(p.tx)
	if err != nil {
		return err
	}
	if existing != nil {
		return reject(CodeWrongState, "", "this location already holds the competition %q", existing.Name)
	}
	if err := nonEmpty(c.Name, "name"); err != nil {
		return err
	}
	if c.Settings == nil {
		c.Settings = Settings{}
	}
	if err := checkScoreUndo(c.Settings); err != nil {
		return err
	}
	if err := checkPlannedStart(c.Settings); err != nil {
		return err
	}
	return checkCompression(c.Settings)
}

func (c *CompetitionCreate) apply(tx *sql.Tx) error {
	settings, err := json.Marshal(c.Settings)
	if err != nil {
		return err
	}
	return exec(tx, "INSERT INTO competition(id, name, theme, status, settings) VALUES (1, ?, ?, ?, ?)", c.Name, c.Theme, StatusSetup, string(settings))
}

// CompetitionUpdate changes the competition's name, theme or settings. A
// settings patch merges keys; a null value removes one.
type CompetitionUpdate struct {
	Name     *string  `json:"name,omitempty"`
	Theme    *string  `json:"theme,omitempty"`
	Settings Settings `json:"settings,omitempty"`
}

func (c *CompetitionUpdate) Kind() string   { return "competition.update" }
func (c *CompetitionUpdate) Target() string { return "competition" }

func (c *CompetitionUpdate) prepare(p *prep) error {
	if err := requireCompetition(p); err != nil {
		return err
	}
	if c.Name != nil {
		if err := nonEmpty(*c.Name, "name"); err != nil {
			return err
		}
	}
	// JoinCodeOf takes only text for a code, so a number would be stored and
	// shown and ask nothing of a device (4.14).
	if code, set := c.Settings[SettingJoinCode]; set && code != nil {
		if _, text := code.(string); !text {
			return reject(CodeInvalid, "settings."+SettingJoinCode, "the join code must be text")
		}
	}
	if err := checkScoreUndo(c.Settings); err != nil {
		return err
	}
	if err := checkPlannedStart(c.Settings); err != nil {
		return err
	}
	return checkCompression(c.Settings)
}

func (c *CompetitionUpdate) apply(tx *sql.Tx) error {
	cur, err := GetCompetition(tx)
	if err != nil {
		return err
	}
	if c.Name != nil {
		cur.Name = *c.Name
	}
	if c.Theme != nil {
		cur.Theme = *c.Theme
	}
	for k, v := range c.Settings {
		if v == nil {
			delete(cur.Settings, k)
		} else {
			cur.Settings[k] = v
		}
	}
	settings, err := json.Marshal(cur.Settings)
	if err != nil {
		return err
	}
	return exec(tx, "UPDATE competition SET name=?, theme=?, settings=? WHERE id=1", cur.Name, cur.Theme, string(settings))
}

// LabelsSet defines the labels of one category (2.9), replacing the list. A
// label still used by a competitor or event cannot be removed.
type LabelsSet struct {
	Category string   `json:"category"`
	Values   []string `json:"values"`
}

func (c *LabelsSet) Kind() string   { return "labels.set" }
func (c *LabelsSet) Target() string { return "labels/" + c.Category }

func (c *LabelsSet) prepare(p *prep) error {
	if err := requireCompetition(p); err != nil {
		return err
	}
	if !isCategory(c.Category) {
		return reject(CodeInvalid, "category", "%q is not a label category (%s)", c.Category, strings.Join(Categories, ", "))
	}
	seen := map[string]bool{}
	for i, v := range c.Values {
		if strings.TrimSpace(v) != v || v == "" {
			return reject(CodeInvalid, fmt.Sprintf("values[%d]", i), "a label is text without surrounding spaces")
		}
		if seen[v] {
			return reject(CodeDuplicate, fmt.Sprintf("values[%d]", i), "label %q is listed twice", v)
		}
		seen[v] = true
	}
	current, err := GetLabels(p.tx)
	if err != nil {
		return err
	}
	for _, old := range current[c.Category] {
		if seen[old] {
			continue
		}
		users, err := labelUsers(p.tx, c.Category, old)
		if err != nil {
			return err
		}
		if users > 0 {
			return reject(CodeInUse, "values", "label %q is still used by %d record(s); change them first", old, users)
		}
	}
	return nil
}

func labelUsers(q DB, category, value string) (int, error) {
	col := map[string]string{CategoryGender: "gender", CategoryAgeGroup: "age_group", CategoryExperience: "experience"}[category]
	n, err := count(q, "SELECT count(*) FROM competitors WHERE "+col+"=?", value)
	if err != nil {
		return 0, err
	}
	m, err := count(q, "SELECT count(*) FROM events WHERE json_extract(labels, ?) = ?", "$.\""+category+"\"", value)
	return n + m, err
}

func (c *LabelsSet) apply(tx *sql.Tx) error {
	if err := exec(tx, "DELETE FROM labels WHERE category=?", c.Category); err != nil {
		return err
	}
	for i, v := range c.Values {
		if err := exec(tx, "INSERT INTO labels(category, value, pos) VALUES (?, ?, ?)", c.Category, v, i); err != nil {
			return err
		}
	}
	return nil
}

// ---- rings ----

// RingCreate adds a ring (2.1). ID, Key (when empty) and Order are filled
// in by the server.
type RingCreate struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Name  string `json:"name"`
	Order string `json:"order"`
	Place *Place `json:"place,omitempty"`
}

func (c *RingCreate) Kind() string   { return "ring.create" }
func (c *RingCreate) Target() string { return c.ID }

func (c *RingCreate) prepare(p *prep) error {
	if err := requireCompetition(p); err != nil {
		return err
	}
	if err := nonEmpty(c.Name, "name"); err != nil {
		return err
	}
	if err := requireFreeRingName(p, c.Name, ""); err != nil {
		return err
	}
	var err error
	if c.Key, err = assignKey(p, "rings", c.Key, ""); err != nil {
		return err
	}
	if c.Order, err = placement(p, "rings", "1=1", nil, "", c.Place); err != nil {
		return err
	}
	c.ID = p.newID()
	return nil
}

func (c *RingCreate) apply(tx *sql.Tx) error {
	return exec(tx, "INSERT INTO rings(id, key, name, ord, status) VALUES (?, ?, ?, ?, ?)", c.ID, c.Key, c.Name, c.Order, StatusActive)
}

// RingUpdate renames, reorders, re-keys or retires a ring (13.2). Fields
// left nil are unchanged.
type RingUpdate struct {
	ID     string  `json:"id"`
	Key    *string `json:"key,omitempty"`
	Name   *string `json:"name,omitempty"`
	Status *string `json:"status,omitempty"`
	Place  *Place  `json:"place,omitempty"`
	Order  string  `json:"order,omitempty"`
}

func (c *RingUpdate) Kind() string   { return "ring.update" }
func (c *RingUpdate) Target() string { return c.ID }

func (c *RingUpdate) prepare(p *prep) error {
	ring, err := GetRing(p.tx, c.ID)
	if err != nil {
		return err
	}
	if ring == nil {
		return reject(CodeNotFound, "id", "no such ring")
	}
	if c.Key != nil {
		if _, err := assignKey(p, "rings", *c.Key, c.ID); err != nil {
			return err
		}
	}
	if c.Name != nil {
		if err := nonEmpty(*c.Name, "name"); err != nil {
			return err
		}
		if err := requireFreeRingName(p, *c.Name, c.ID); err != nil {
			return err
		}
	}
	if c.Status != nil {
		if err := oneOf(*c.Status, "status", StatusActive, StatusRetired); err != nil {
			return err
		}
		if *c.Status == StatusRetired {
			n, err := count(p.tx, "SELECT count(*) FROM events WHERE ring_id=? AND status=?", c.ID, StatusActive)
			if err != nil {
				return err
			}
			if n > 0 {
				return reject(CodeInUse, "status", "ring %q still has %d active event(s); move or retire them first", ring.Name, n)
			}
		}
	}
	if c.Place != nil {
		if c.Order, err = placement(p, "rings", "1=1", nil, c.ID, c.Place); err != nil {
			return err
		}
	}
	return nil
}

func (c *RingUpdate) apply(tx *sql.Tx) error {
	ring, err := GetRing(tx, c.ID)
	if err != nil {
		return err
	}
	if ring == nil {
		return errors.New("ring.update: no such ring")
	}
	set(&ring.Key, c.Key)
	set(&ring.Name, c.Name)
	set(&ring.Status, c.Status)
	if c.Order != "" {
		ring.Order = c.Order
	}
	return exec(tx, "UPDATE rings SET key=?, name=?, ord=?, status=? WHERE id=?", ring.Key, ring.Name, ring.Order, ring.Status, c.ID)
}

// SameRingName reports whether two ring names are one to a reader: letter
// case and the spaces around them do not tell rings apart.
func SameRingName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// RingNameFree refuses a name that another of the rings has (13.2). A retired
// ring keeps its name, since it can be reinstated. exclude is the ring that is
// to have the name, or empty for a new one.
func RingNameFree(rings []Ring, name, exclude string) error {
	for _, r := range rings {
		switch {
		case r.ID == exclude || !SameRingName(r.Name, name):
		case r.Status == StatusRetired:
			return reject(CodeDuplicate, "name", "the retired ring %q has this name; reinstate it instead", r.Name)
		default:
			return reject(CodeDuplicate, "name", "a ring named %q already exists", r.Name)
		}
	}
	return nil
}

func requireFreeRingName(p *prep, name, exclude string) error {
	rings, err := ListRings(p.tx)
	if err != nil {
		return err
	}
	return RingNameFree(rings, name, exclude)
}

func set[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

// ---- competitors ----

// CompetitorCreate registers a competitor (2.9, 2.11).
type CompetitorCreate struct {
	ID            string `json:"id"`
	Key           string `json:"key"`
	Name          string `json:"name"`
	Bib           string `json:"bib"`
	Team          string `json:"team"`
	Gender        string `json:"gender"`
	AgeGroup      string `json:"age_group"`
	Experience    string `json:"experience"`
	Contact       string `json:"contact"`
	PublicBibOnly bool   `json:"public_bib_only"`
}

func (c *CompetitorCreate) Kind() string   { return "competitor.create" }
func (c *CompetitorCreate) Target() string { return c.ID }

func (c *CompetitorCreate) prepare(p *prep) error {
	if err := requireCompetition(p); err != nil {
		return err
	}
	if err := nonEmpty(c.Name, "name"); err != nil {
		return err
	}
	for _, l := range []struct{ cat, val, field string }{
		{CategoryGender, c.Gender, "gender"}, {CategoryAgeGroup, c.AgeGroup, "age_group"}, {CategoryExperience, c.Experience, "experience"},
	} {
		if err := checkLabel(p, l.cat, l.val, l.field); err != nil {
			return err
		}
	}
	var err error
	if c.Key, err = assignKey(p, "competitors", c.Key, ""); err != nil {
		return err
	}
	c.ID = p.newID()
	return nil
}

func (c *CompetitorCreate) apply(tx *sql.Tx) error {
	return exec(tx, `INSERT INTO competitors(id, key, name, bib, team, gender, age_group, experience, contact, public_bib_only, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Key, c.Name, c.Bib, c.Team, c.Gender, c.AgeGroup, c.Experience, c.Contact, c.PublicBibOnly, StatusActive)
}

// CompetitorUpdate edits a competitor; nil fields are unchanged.
type CompetitorUpdate struct {
	ID            string  `json:"id"`
	Key           *string `json:"key,omitempty"`
	Name          *string `json:"name,omitempty"`
	Bib           *string `json:"bib,omitempty"`
	Team          *string `json:"team,omitempty"`
	Gender        *string `json:"gender,omitempty"`
	AgeGroup      *string `json:"age_group,omitempty"`
	Experience    *string `json:"experience,omitempty"`
	Contact       *string `json:"contact,omitempty"`
	PublicBibOnly *bool   `json:"public_bib_only,omitempty"`
	Status        *string `json:"status,omitempty"`
}

func (c *CompetitorUpdate) Kind() string   { return "competitor.update" }
func (c *CompetitorUpdate) Target() string { return c.ID }

func (c *CompetitorUpdate) prepare(p *prep) error {
	cur, err := GetCompetitor(p.tx, c.ID)
	if err != nil {
		return err
	}
	if cur == nil {
		return reject(CodeNotFound, "id", "no such competitor")
	}
	if c.Key != nil {
		if _, err := assignKey(p, "competitors", *c.Key, c.ID); err != nil {
			return err
		}
	}
	if c.Name != nil {
		if err := nonEmpty(*c.Name, "name"); err != nil {
			return err
		}
	}
	for _, l := range []struct {
		cat   string
		val   *string
		field string
	}{
		{CategoryGender, c.Gender, "gender"}, {CategoryAgeGroup, c.AgeGroup, "age_group"}, {CategoryExperience, c.Experience, "experience"},
	} {
		if l.val != nil {
			if err := checkLabel(p, l.cat, *l.val, l.field); err != nil {
				return err
			}
		}
	}
	if c.Status != nil {
		if err := oneOf(*c.Status, "status", StatusActive, StatusRetired); err != nil {
			return err
		}
		if *c.Status == StatusRetired {
			n, err := count(p.tx, "SELECT count(*) FROM entries WHERE competitor_id=? AND status=?", c.ID, StatusActive)
			if err != nil {
				return err
			}
			if n > 0 {
				return reject(CodeInUse, "status", "%q still has %d active entry(ies); withdraw them first", cur.Name, n)
			}
		}
	}
	return nil
}

func (c *CompetitorUpdate) apply(tx *sql.Tx) error {
	cur, err := GetCompetitor(tx, c.ID)
	if err != nil {
		return err
	}
	if cur == nil {
		return errors.New("competitor.update: no such competitor")
	}
	set(&cur.Key, c.Key)
	set(&cur.Name, c.Name)
	set(&cur.Bib, c.Bib)
	set(&cur.Team, c.Team)
	set(&cur.Gender, c.Gender)
	set(&cur.AgeGroup, c.AgeGroup)
	set(&cur.Experience, c.Experience)
	set(&cur.Contact, c.Contact)
	set(&cur.PublicBibOnly, c.PublicBibOnly)
	set(&cur.Status, c.Status)
	return exec(tx, `UPDATE competitors SET key=?, name=?, bib=?, team=?, gender=?, age_group=?, experience=?, contact=?, public_bib_only=?, status=? WHERE id=?`,
		cur.Key, cur.Name, cur.Bib, cur.Team, cur.Gender, cur.AgeGroup, cur.Experience, cur.Contact, cur.PublicBibOnly, cur.Status, c.ID)
}

// ---- events ----

// EventCreate adds an event to a ring under one ruleset version (2.9, 3.5).
// PairingAllowed left nil takes the ruleset's default (23.14).
type EventCreate struct {
	ID             string            `json:"id"`
	Key            string            `json:"key"`
	Name           string            `json:"name"`
	Ring           string            `json:"ring"`
	RingKey        string            `json:"ring_key,omitempty"` // alternative to Ring
	Ruleset        RulesetRef        `json:"ruleset"`
	Style          string            `json:"style"`
	Labels         map[string]string `json:"labels"`
	PairingAllowed *bool             `json:"pairing_allowed"`
	Order          string            `json:"order"`
	Place          *Place            `json:"place,omitempty"`
}

func (c *EventCreate) Kind() string   { return "event.create" }
func (c *EventCreate) Target() string { return c.ID }

func (c *EventCreate) prepare(p *prep) error {
	if err := requireCompetition(p); err != nil {
		return err
	}
	if err := nonEmpty(c.Name, "name"); err != nil {
		return err
	}
	var err error
	if c.Ring, err = resolve(p, "rings", c.Ring, c.RingKey, "ring"); err != nil {
		return err
	}
	if err := requireActiveRing(p, c.Ring); err != nil {
		return err
	}
	def, err := p.model.rulesets.require(p.tx, c.Ruleset, "ruleset")
	if err != nil {
		return err
	}
	if err := checkStyle(def, c.Style, "style"); err != nil {
		return err
	}
	if c.Labels == nil {
		c.Labels = map[string]string{}
	}
	if err := checkLabels(p, c.Labels, "labels"); err != nil {
		return err
	}
	allowed, err := checkPairing(def, c.PairingAllowed, "pairing_allowed")
	if err != nil {
		return err
	}
	c.PairingAllowed = &allowed
	if c.Key, err = assignKey(p, "events", c.Key, ""); err != nil {
		return err
	}
	if c.Order, err = placement(p, "events", "ring_id=?", []any{c.Ring}, "", c.Place); err != nil {
		return err
	}
	c.ID = p.newID()
	return nil
}

func requireActiveRing(p *prep, id string) error {
	ring, err := GetRing(p.tx, id)
	if err != nil {
		return err
	}
	if ring == nil {
		return reject(CodeNotFound, "ring", "no such ring")
	}
	if ring.Status != StatusActive {
		return reject(CodeWrongState, "ring", "ring %q is retired", ring.Name)
	}
	return nil
}

func (c *EventCreate) apply(tx *sql.Tx) error {
	labels, err := json.Marshal(c.Labels)
	if err != nil {
		return err
	}
	allowed := c.PairingAllowed != nil && *c.PairingAllowed
	return exec(tx, `INSERT INTO events(id, key, name, ring_id, ord, ruleset_id, ruleset_version, style, labels, pairing_allowed, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Key, c.Name, c.Ring, c.Order, c.Ruleset.ID, c.Ruleset.Version, c.Style, string(labels), allowed, StatusActive)
}

// EventUpdate edits an event: rename, re-key, move to another ring, reorder,
// change ruleset version or style, relabel, switch pairing, retire (3.5,
// 3.6, 13.2, 23.14). Labels, when given, replace the whole map. A ruleset
// change for an event whose routines have inputs needs Confirm (3.6).
type EventUpdate struct {
	ID             string             `json:"id"`
	Key            *string            `json:"key,omitempty"`
	Name           *string            `json:"name,omitempty"`
	Ring           *string            `json:"ring,omitempty"`
	RingKey        string             `json:"ring_key,omitempty"` // alternative to Ring
	Ruleset        *RulesetRef        `json:"ruleset,omitempty"`
	Style          *string            `json:"style,omitempty"`
	Labels         *map[string]string `json:"labels,omitempty"`
	PairingAllowed *bool              `json:"pairing_allowed,omitempty"`
	Status         *string            `json:"status,omitempty"`
	Place          *Place             `json:"place,omitempty"`
	Order          string             `json:"order,omitempty"`
	// Confirm carries Confirmed once the organizer accepted a change that
	// needs it, and the chosen handling of inputs for a ruleset change:
	// "keep" (another version of the same ruleset) or "discard".
	Confirm string `json:"confirm,omitempty"`
	// AffectsRing is set by the server when a confirmed change touches the
	// ring's current routine; the gateway tells its head judge (13.4).
	AffectsRing string `json:"affects_ring,omitempty"`
}

func (c *EventUpdate) Kind() string   { return "event.update" }
func (c *EventUpdate) Target() string { return c.ID }

// RoutinesHaveInputs reports whether any routine of an event has inputs, and
// RoutineHasInputs whether an entry's routine has. They are replaced by the
// package that owns inputs (task 16); until then no routine has any.
var (
	RoutinesHaveInputs = func(q DB, eventID string) (bool, error) { return false, nil }
	RoutineHasInputs   = func(q DB, entryID string) (bool, error) { return false, nil }
)

func (c *EventUpdate) prepare(p *prep) error {
	cur, err := GetEvent(p.tx, c.ID)
	if err != nil {
		return err
	}
	if cur == nil {
		return reject(CodeNotFound, "id", "no such event")
	}
	if c.Key != nil {
		if _, err := assignKey(p, "events", *c.Key, c.ID); err != nil {
			return err
		}
	}
	if c.Name != nil {
		if err := nonEmpty(*c.Name, "name"); err != nil {
			return err
		}
	}
	ref, style := cur.Ruleset, cur.Style
	if c.Ruleset != nil {
		ref = *c.Ruleset
	}
	if c.Style != nil {
		style = *c.Style
	}
	def, err := p.model.rulesets.require(p.tx, ref, "ruleset")
	if err != nil {
		return err
	}
	if c.Ruleset != nil && *c.Ruleset != cur.Ruleset {
		has, err := RoutinesHaveInputs(p.tx, c.ID)
		if err != nil {
			return err
		}
		if has {
			sameRuleset := c.Ruleset.ID == cur.Ruleset.ID
			switch {
			case c.Confirm == "discard", c.Confirm == "keep" && sameRuleset:
			case sameRuleset:
				return reject(CodeConfirmation, "ruleset", "routines in this event have inputs; confirm with keep (recalculate under %s) or discard", ref)
			default:
				return reject(CodeConfirmation, "ruleset", "routines in this event have inputs, which have no meaning under %s; confirm with discard", ref)
			}
		}
	}
	if c.Ruleset != nil || c.Style != nil {
		if err := checkStyle(def, style, "style"); err != nil {
			return err
		}
		if err := checkEntriesDeclared(p, c.ID, def, style); err != nil {
			return err
		}
	}
	if c.Labels != nil {
		if *c.Labels == nil {
			*c.Labels = map[string]string{}
		}
		if err := checkLabels(p, *c.Labels, "labels"); err != nil {
			return err
		}
	}
	allowed := cur.PairingAllowed
	if c.PairingAllowed != nil {
		allowed = *c.PairingAllowed
	}
	if c.PairingAllowed != nil || c.Ruleset != nil {
		if c.PairingAllowed == nil && c.Ruleset != nil {
			// A ruleset change re-derives the default unless set explicitly.
			allowed = def.Pairing
		}
		if _, err := checkPairing(def, &allowed, "pairing_allowed"); err != nil {
			return err
		}
		c.PairingAllowed = &allowed
	}
	if c.Status != nil {
		if err := oneOf(*c.Status, "status", StatusActive, StatusRetired); err != nil {
			return err
		}
		if *c.Status == StatusRetired {
			n, err := count(p.tx, "SELECT count(*) FROM entries WHERE event_id=? AND status=?", c.ID, StatusActive)
			if err != nil {
				return err
			}
			if n > 0 {
				return reject(CodeInUse, "status", "event %q still has %d active entry(ies); move or withdraw them first", cur.Name, n)
			}
		}
	}
	if c.RingKey != "" && c.Ring == nil {
		id, err := resolve(p, "rings", "", c.RingKey, "ring")
		if err != nil {
			return err
		}
		c.Ring = &id
	}
	ring := cur.RingID
	set(&ring, c.Ring)
	// An active event is never in a retired ring (13.2).
	if ring != cur.RingID || c.Status != nil && *c.Status == StatusActive {
		if err := requireActiveRing(p, ring); err != nil {
			return err
		}
	}
	if ring != cur.RingID {
		if err := checkDestinationLayout(p, ring, ref, c.Confirm); err != nil {
			return err
		}
	}
	if c.Place != nil || ring != cur.RingID {
		if c.Order, err = placement(p, "events", "ring_id=?", []any{ring}, c.ID, c.Place); err != nil {
			return err
		}
	}
	c.AffectsRing = ""
	if c.Ruleset != nil || c.Style != nil || c.Ring != nil || c.Status != nil || c.Place != nil {
		current, err := CurrentEntries(p.tx, cur.RingID)
		if err != nil {
			return err
		}
		for _, id := range current {
			if e, _ := GetEntry(p.tx, id); e != nil && e.EventID == c.ID {
				confirm := c.Confirm
				if confirm == "keep" || confirm == "discard" {
					confirm = Confirmed
				}
				if c.AffectsRing, err = liveGuard(p, id, confirm, "event", true); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

func (c *EventUpdate) apply(tx *sql.Tx) error {
	cur, err := GetEvent(tx, c.ID)
	if err != nil {
		return err
	}
	if cur == nil {
		return errors.New("event.update: no such event")
	}
	if c.Ring != nil && *c.Ring != cur.RingID {
		// The ring it leaves goes on from its place (StandsAt).
		if err := exec(tx, "UPDATE cursors SET left_event=?, left_entry='' WHERE ring_id=? AND entry_id IN (SELECT id "+eventEntries+")", cur.Order, cur.RingID, c.ID); err != nil {
			return err
		}
	}
	set(&cur.Key, c.Key)
	set(&cur.Name, c.Name)
	set(&cur.RingID, c.Ring)
	set(&cur.Ruleset, c.Ruleset)
	set(&cur.Style, c.Style)
	set(&cur.Labels, c.Labels)
	set(&cur.PairingAllowed, c.PairingAllowed)
	set(&cur.Status, c.Status)
	if c.Order != "" {
		cur.Order = c.Order
	}
	labels, err := json.Marshal(cur.Labels)
	if err != nil {
		return err
	}
	return exec(tx, `UPDATE events SET key=?, name=?, ring_id=?, ord=?, ruleset_id=?, ruleset_version=?, style=?, labels=?, pairing_allowed=?, status=? WHERE id=?`,
		cur.Key, cur.Name, cur.RingID, cur.Order, cur.Ruleset.ID, cur.Ruleset.Version, cur.Style, string(labels), cur.PairingAllowed, cur.Status, c.ID)
}

// ---- entries ----

// EntryCreate enters a competitor in an event, creating the routine with it
// (5.1). Declared content is validated for form and code existence (2.10).
type EntryCreate struct {
	ID         string `json:"id"`
	RoutineID  string `json:"routine_id"`
	Key        string `json:"key"`
	Event      string `json:"event"`
	Competitor string `json:"competitor"`
	// EventKey and CompetitorKey are alternatives to Event and Competitor,
	// for batches that refer to records by record key (design §8.3).
	EventKey      string   `json:"event_key,omitempty"`
	CompetitorKey string   `json:"competitor_key,omitempty"`
	Declared      []string `json:"declared,omitempty"`
	Order         string   `json:"order"`
	Place         *Place   `json:"place,omitempty"`
}

func (c *EntryCreate) Kind() string   { return "entry.create" }
func (c *EntryCreate) Target() string { return c.ID }

func (c *EntryCreate) prepare(p *prep) error {
	if err := requireCompetition(p); err != nil {
		return err
	}
	var err error
	if c.Event, err = resolve(p, "events", c.Event, c.EventKey, "event"); err != nil {
		return err
	}
	if c.Competitor, err = resolve(p, "competitors", c.Competitor, c.CompetitorKey, "competitor"); err != nil {
		return err
	}
	event, err := requireActiveEvent(p, c.Event, "event")
	if err != nil {
		return err
	}
	comp, err := GetCompetitor(p.tx, c.Competitor)
	if err != nil {
		return err
	}
	if comp == nil {
		return reject(CodeNotFound, "competitor", "no such competitor")
	}
	if comp.Status != StatusActive {
		return reject(CodeWrongState, "competitor", "competitor %q is retired", comp.Name)
	}
	if err := uniqueEntry(p, c.Event, c.Competitor, ""); err != nil {
		return err
	}
	def, err := p.model.rulesets.require(p.tx, event.Ruleset, "event")
	if err != nil {
		return err
	}
	if len(c.Declared) == 0 {
		c.Declared = nil
	}
	if err := checkDeclared(def, event.Style, c.Declared, "declared"); err != nil {
		return err
	}
	if c.Key, err = assignKey(p, "entries", c.Key, ""); err != nil {
		return err
	}
	if c.Order, err = placement(p, "entries", "event_id=?", []any{c.Event}, "", c.Place); err != nil {
		return err
	}
	c.ID = p.newID()
	c.RoutineID = p.newID()
	return nil
}

func requireActiveEvent(p *prep, id, field string) (*Event, error) {
	event, err := GetEvent(p.tx, id)
	if err != nil {
		return nil, err
	}
	if event == nil {
		return nil, reject(CodeNotFound, field, "no such event")
	}
	if event.Status != StatusActive {
		return nil, reject(CodeWrongState, field, "event %q is retired", event.Name)
	}
	return event, nil
}

func uniqueEntry(p *prep, eventID, competitorID, exclude string) error {
	var id, status string
	err := p.tx.QueryRow("SELECT id, status FROM entries WHERE event_id=? AND competitor_id=?", eventID, competitorID).Scan(&id, &status)
	switch {
	case errors.Is(err, sql.ErrNoRows), err == nil && id == exclude:
		return nil
	case err != nil:
		return err
	case status == StatusWithdrawn:
		return reject(CodeDuplicate, "competitor", "this competitor already has a withdrawn entry in the event; reinstate it instead")
	}
	return reject(CodeDuplicate, "competitor", "this competitor is already entered in the event")
}

func (c *EntryCreate) apply(tx *sql.Tx) error {
	declared, err := declaredJSON(c.Declared)
	if err != nil {
		return err
	}
	if err := exec(tx, "INSERT INTO entries(id, key, event_id, competitor_id, ord, status, declared) VALUES (?, ?, ?, ?, ?, ?, ?)",
		c.ID, c.Key, c.Event, c.Competitor, c.Order, StatusActive, declared); err != nil {
		return err
	}
	return exec(tx, "INSERT INTO routines(id, entry_id, state, attempt) VALUES (?, ?, ?, 1)", c.RoutineID, c.ID, RoutineScoring)
}

func declaredJSON(declared []string) (any, error) {
	if declared == nil {
		return nil, nil
	}
	b, err := json.Marshal(declared)
	return string(b), err
}

// EntryUpdate re-keys an entry, changes its declared content, moves it in
// the running order or to another event, or withdraws and reinstates it
// (13.1, 13.5). Withdrawing or moving an entry whose routine is published
// needs Confirm (13.6). Declared set to an empty list clears the content.
type EntryUpdate struct {
	ID       string    `json:"id"`
	Key      *string   `json:"key,omitempty"`
	Event    *string   `json:"event,omitempty"`
	EventKey string    `json:"event_key,omitempty"` // alternative to Event
	Declared *[]string `json:"declared,omitempty"`
	Status   *string   `json:"status,omitempty"`
	Place    *Place    `json:"place,omitempty"`
	Order    string    `json:"order,omitempty"`
	Confirm  string    `json:"confirm,omitempty"`
	// ClearChecklists is set by the server when a declaration change
	// discards checklists given against the old one (9.5).
	ClearChecklists bool `json:"clear_checklists,omitempty"`
	// AffectsRing is set by the server when a confirmed change touches a
	// ring's current routine; the gateway tells its head judge (13.4).
	AffectsRing string `json:"affects_ring,omitempty"`
}

func (c *EntryUpdate) Kind() string   { return "entry.update" }
func (c *EntryUpdate) Target() string { return c.ID }

func (c *EntryUpdate) prepare(p *prep) error {
	cur, err := GetEntry(p.tx, c.ID)
	if err != nil {
		return err
	}
	if cur == nil {
		return reject(CodeNotFound, "id", "no such entry")
	}
	if c.Key != nil {
		if _, err := assignKey(p, "entries", *c.Key, c.ID); err != nil {
			return err
		}
	}
	if c.EventKey != "" && c.Event == nil {
		id, err := resolve(p, "events", "", c.EventKey, "event")
		if err != nil {
			return err
		}
		c.Event = &id
	}
	eventID := cur.EventID
	moving := c.Event != nil && *c.Event != cur.EventID
	if moving {
		eventID = *c.Event
		if err := uniqueEntry(p, eventID, cur.CompetitorID, c.ID); err != nil {
			return err
		}
	}
	event, err := requireActiveEvent(p, eventID, "event")
	if err != nil {
		return err
	}
	withdrawing := false
	if c.Status != nil {
		if err := oneOf(*c.Status, "status", StatusActive, StatusWithdrawn); err != nil {
			return err
		}
		withdrawing = *c.Status == StatusWithdrawn && cur.Status != StatusWithdrawn
		if *c.Status == StatusActive {
			comp, err := GetCompetitor(p.tx, cur.CompetitorID)
			if err != nil {
				return err
			}
			if comp.Status != StatusActive {
				return reject(CodeWrongState, "status", "competitor %q is retired", comp.Name)
			}
		}
	}
	if moving || withdrawing {
		routine, err := GetRoutine(p.tx, c.ID)
		if err != nil {
			return err
		}
		if routine != nil && routine.State == RoutinePublished && c.Confirm != Confirmed {
			return reject(CodeConfirmation, "status", "this entry has a published result; moving or withdrawing it changes the rankings of %q", event.Name)
		}
	}
	declared := cur.Declared
	c.ClearChecklists = false
	if c.Declared != nil {
		declared = *c.Declared
		if len(declared) == 0 {
			declared = nil
		}
		if strings.Join(declared, "\x00") != strings.Join(cur.Declared, "\x00") {
			r, err := GetRoutine(p.tx, c.ID)
			if err != nil {
				return err
			}
			if r != nil && r.State == RoutinePublished {
				return reject(CodeWrongState, "declared", "the routine is published; reopen it to correct the declaration (9.5)")
			}
			// Submitted or still being marked (9.2): either was given against the old declaration.
			n, err := checklistPositions(p.tx, c.ID, "")
			if err != nil {
				return err
			}
			if n > 0 {
				if c.Confirm != Confirmed {
					return reject(CodeConfirmation, "declared", "%d checklist(s) were given or begun against the current declaration and will be discarded; confirm to correct it", n)
				}
				c.ClearChecklists = true
			}
		}
	}
	if c.Declared != nil || moving {
		def, err := p.model.rulesets.require(p.tx, event.Ruleset, "event")
		if err != nil {
			return err
		}
		if err := checkDeclared(def, event.Style, declared, "declared"); err != nil {
			return err
		}
	}
	if c.Place != nil || moving {
		if c.Order, err = placement(p, "entries", "event_id=?", []any{eventID}, c.ID, c.Place); err != nil {
			return err
		}
	}
	// Moving, withdrawing or reordering the current entry is confirmed and
	// told to the head judge (13.4); a declaration correction has its own
	// warning (9.5) and only tells the head judge.
	c.AffectsRing = ""
	if moving || withdrawing || c.Place != nil {
		if c.AffectsRing, err = liveGuard(p, c.ID, c.Confirm, "entry", true); err != nil {
			return err
		}
	} else if c.Declared != nil {
		if c.AffectsRing, err = liveGuard(p, c.ID, c.Confirm, "entry", false); err != nil {
			return err
		}
	}
	return nil
}

func (c *EntryUpdate) apply(tx *sql.Tx) error {
	cur, err := GetEntry(tx, c.ID)
	if err != nil {
		return err
	}
	if cur == nil {
		return errors.New("entry.update: no such entry")
	}
	if c.Event != nil && *c.Event != cur.EventID {
		// A ring it leaves goes on from its place (StandsAt).
		from, err := GetEvent(tx, cur.EventID)
		if err != nil {
			return err
		}
		if err := exec(tx, "UPDATE cursors SET left_event=?, left_entry=? WHERE ring_id=? AND entry_id=?", from.Order, cur.Order, from.RingID, c.ID); err != nil {
			return err
		}
	}
	set(&cur.Key, c.Key)
	set(&cur.EventID, c.Event)
	set(&cur.Status, c.Status)
	if c.Declared != nil {
		cur.Declared = *c.Declared
		if len(cur.Declared) == 0 {
			cur.Declared = nil
		}
	}
	if c.Order != "" {
		cur.Order = c.Order
	}
	declared, err := declaredJSON(cur.Declared)
	if err != nil {
		return err
	}
	if c.ClearChecklists {
		if err := exec(tx, "UPDATE checklists SET superseded='cleared' WHERE entry_id=? AND superseded=''", c.ID); err != nil {
			return err
		}
		if err := exec(tx, "DELETE FROM checklist_drafts WHERE entry_id=?", c.ID); err != nil {
			return err
		}
	}
	return exec(tx, "UPDATE entries SET key=?, event_id=?, ord=?, status=?, declared=? WHERE id=?", cur.Key, cur.EventID, cur.Order, cur.Status, declared, c.ID)
}

// ---- rulesets ----

// RulesetAdd adds a ruleset definition to the competition (3.3, 3.5). The
// source is validated in full, examples included; its id and version are
// read from it and must not exist yet.
type RulesetAdd struct {
	Source string     `json:"source"`
	Ref    RulesetRef `json:"ref"`
}

func (c *RulesetAdd) Kind() string   { return "ruleset.add" }
func (c *RulesetAdd) Target() string { return c.Ref.String() }

func (c *RulesetAdd) prepare(p *prep) error {
	def, err := catalog.Load([]byte(c.Source))
	if err != nil {
		var ps ruleset.Problems
		if errors.As(err, &ps) {
			return reject(CodeRuleset, "source", "the definition has %d problem(s):\n%s", len(ps), ps.Error())
		}
		return reject(CodeRuleset, "source", "%v", err)
	}
	c.Ref = RulesetRef{def.ID, def.Version}
	existing, err := p.model.rulesets.Get(p.tx, c.Ref)
	if err != nil {
		return err
	}
	if existing != nil {
		return reject(CodeDuplicate, "source", "ruleset %s already exists; a changed definition is a new version", c.Ref)
	}
	return nil
}

func (c *RulesetAdd) apply(tx *sql.Tx) error {
	return exec(tx, "INSERT INTO rulesets(id, version, source) VALUES (?, ?, ?)", c.Ref.ID, c.Ref.Version, c.Source)
}
