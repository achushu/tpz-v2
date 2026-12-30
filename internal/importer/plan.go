// Package importer is the import pipeline of design §8.1: a competition file
// is validated, matched against the competition by record key (an entry also by
// its competitor and event), previewed as creates, field-level changes, skips,
// conflicts and errors, and, once the organizer confirms, applied as one batch
// of ordinary management commands (Requirement 2.4–2.8). The setup export (2.12) is the same reader and
// writer in reverse. Whole-competition export and restore are the store's log
// file, not this pipeline.
package importer

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"tpz/internal/compfile"
	"tpz/internal/domain"
)

// Action is what the import will do with a record.
type Action string

const (
	Create   Action = "create"
	Change   Action = "change"
	Skip     Action = "skip"     // nothing to change
	Conflict Action = "conflict" // needs the organizer's decision, or touches a routine with inputs
	Error    Action = "error"    // invalid, or depends on a record that is not imported
)

// Resolution is the organizer's answer to a resemblance conflict (2.8).
type Resolution string

const (
	// Same says the file's record is the existing one: it is updated and
	// takes the file's key.
	Same Resolution = "same"
	// Different says it is a new record.
	Different Resolution = "different"
)

// Options steer a plan.
type Options struct {
	// Resolutions answers resemblance conflicts, keyed by the file record's
	// key as "<kind>/<key>", e.g. "competitor/reg-1042".
	Resolutions map[string]Resolution
	// ContinueWithErrors imports the valid records when some are invalid
	// (2.5); otherwise an error anywhere stops the import.
	ContinueWithErrors bool
	// Source names the file for the audit log's reason texts.
	Source string
}

// FieldChange is one field's old and new value.
type FieldChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// Resemblance is an existing record a new one resembles.
type Resemblance struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// Item is one record of the preview.
type Item struct {
	Kind    string        `json:"kind"` // competition, labels, ring, competitor, event, entry
	Key     string        `json:"key"`
	Name    string        `json:"name"`
	Action  Action        `json:"action"`
	Changes []FieldChange `json:"changes,omitempty"`
	// Reason explains a skip, conflict or error.
	Reason    string       `json:"reason,omitempty"`
	Resembles *Resemblance `json:"resembles,omitempty"`

	// existing is the matched record's server id, "" for a new record.
	existing string
	// skipped is true when the record will not be imported: an error, an
	// unresolved conflict, or a dependency on one.
	skipped bool
	cmd     domain.Command
}

// NewLabel is a label the import will define, with how many of the file's
// competitors and events have it: one that is misspelt stands out (2.4).
type NewLabel struct {
	Value   string `json:"value"`
	Records int    `json:"records"`
}

// Preview is what the organizer confirms (2.4).
type Preview struct {
	Items []Item `json:"items"`
	// Problems are problems that concern the file as a whole, not a record;
	// any of them stops the import.
	Problems []string       `json:"problems,omitempty"`
	Counts   map[Action]int `json:"counts"`
	// NewLabels are label values the import will define, per category.
	NewLabels map[string][]NewLabel `json:"new_labels,omitempty"`
	// First is true when the competition held no ring, competitor, event or
	// entry when the preview was planned: every valid record of the file is
	// then a create, which a screen counts by type instead of listing (2.4).
	First bool `json:"first,omitempty"`
}

// CanApply reports whether the preview can be applied with the options it
// was planned under.
func (p *Preview) CanApply(opts Options) bool {
	if len(p.Problems) > 0 {
		return false
	}
	if p.Counts[Error] > 0 && !opts.ContinueWithErrors {
		return false
	}
	return true
}

// commands returns the management commands of the records that will be
// imported, in dependency order.
func (p *Preview) commands() []domain.Command {
	var out []domain.Command
	for _, it := range p.Items {
		if it.cmd != nil && !it.skipped {
			out = append(out, it.cmd)
		}
	}
	return out
}

// Plan validates a file against the competition and matches it, producing
// the preview. It reads through q and changes nothing.
func Plan(q domain.DB, rulesets *domain.Rulesets, src []byte, opts Options) (*Preview, error) {
	p := &Preview{Counts: map[Action]int{}}
	doc, ps := compfile.Parse(src)
	if len(ps) > 0 {
		for _, pr := range ps {
			p.Problems = append(p.Problems, pr.Error())
		}
		return p, nil
	}
	problems := doc.Validate(&compfile.StoreContext{Q: q, Rulesets: rulesets})
	pl := &planner{q: q, rulesets: rulesets, f: doc.File, opts: opts, p: p, problems: map[string][]string{}}
	for _, pr := range problems {
		if pr.Record == "" || pr.Key == "" {
			p.Problems = append(p.Problems, pr.Error())
			continue
		}
		k := pr.Record + "/" + pr.Key
		pl.problems[k] = append(pl.problems[k], pr.Message)
	}
	if err := pl.run(); err != nil {
		return nil, err
	}
	for _, it := range p.Items {
		p.Counts[it.Action]++
	}
	return p, nil
}

type planner struct {
	q        domain.DB
	rulesets *domain.Rulesets
	f        *compfile.File
	opts     Options
	p        *Preview
	// problems from validation per "<kind>/<key>".
	problems map[string][]string
	// statuses of the file's rings, competitors and events after the import,
	// per "<kind>/<key>". One that is not imported has none (see lacking).
	statuses map[string]string
	// ids are the identifiers of the competitors that the file's were matched
	// with, by the file's record key: one that is the same record under another
	// key has that key only once the import is applied (see entryOf).
	ids       map[string]string
	labels    map[string][]string // existing labels per category
	newLabels map[string]map[string]bool
}

func (pl *planner) add(it Item) {
	if it.Action == Error || (it.Action == Conflict) {
		it.skipped = true
	}
	pl.p.Items = append(pl.p.Items, it)
}

func (pl *planner) run() error {
	pl.statuses = map[string]string{}
	pl.ids = map[string]string{}
	pl.newLabels = map[string]map[string]bool{}
	var err error
	if pl.labels, err = domain.GetLabels(pl.q); err != nil {
		return err
	}
	if pl.p.First, err = pl.first(); err != nil {
		return err
	}
	if err := pl.competition(); err != nil {
		return err
	}
	afterCompetition := len(pl.p.Items)
	if err := pl.rings(); err != nil {
		return err
	}
	if err := pl.competitors(); err != nil {
		return err
	}
	if err := pl.events(); err != nil {
		return err
	}
	if err := pl.entries(); err != nil {
		return err
	}
	// Labels come after the competition and before the records that use
	// them; they are planned last because the records say which values are
	// new.
	labels := pl.labelItems()
	items := append([]Item{}, pl.p.Items[:afterCompetition]...)
	items = append(items, labels...)
	pl.p.Items = append(items, pl.p.Items[afterCompetition:]...)
	return nil
}

// first reports whether the competition has no records for the file's to
// match: no ring and no competitor, retired ones included. An event needs a
// ring and an entry needs both, so there is then none of those either.
func (pl *planner) first() (bool, error) {
	rings, err := domain.ListRings(pl.q)
	if err != nil || len(rings) > 0 {
		return false, err
	}
	competitors, err := domain.ListCompetitors(pl.q)
	return len(competitors) == 0, err
}

func (pl *planner) competition() error {
	cur, err := domain.GetCompetition(pl.q)
	if err != nil {
		return err
	}
	fc := pl.f.Competition
	if cur == nil {
		if fc == nil || fc.Name == "" {
			pl.p.Problems = append(pl.p.Problems, "this location has no competition yet; the file must name one under competition.name")
			return nil
		}
		pl.add(Item{Kind: "competition", Key: "competition", Name: fc.Name, Action: Create,
			Changes: []FieldChange{{Field: "name", To: fc.Name}, {Field: "theme", To: fc.Theme}},
			cmd:     &domain.CompetitionCreate{Name: fc.Name, Theme: fc.Theme}})
		return nil
	}
	if fc == nil {
		return nil
	}
	upd := &domain.CompetitionUpdate{}
	var changes []FieldChange
	if fc.Name != "" && fc.Name != cur.Name {
		upd.Name = &fc.Name
		changes = append(changes, FieldChange{"name", cur.Name, fc.Name})
	}
	if fc.Theme != "" && fc.Theme != cur.Theme {
		upd.Theme = &fc.Theme
		changes = append(changes, FieldChange{"theme", cur.Theme, fc.Theme})
	}
	if len(changes) == 0 {
		pl.add(Item{Kind: "competition", Key: "competition", Name: cur.Name, Action: Skip, Reason: "unchanged"})
		return nil
	}
	pl.add(Item{Kind: "competition", Key: "competition", Name: cur.Name, Action: Change, Changes: changes, cmd: upd})
	return nil
}

// useLabel records a label value the import needs, returning false when it
// is already defined.
func (pl *planner) useLabel(category, value string) {
	if value == "" {
		return
	}
	for _, x := range pl.labels[category] {
		if x == value {
			return
		}
	}
	if pl.newLabels[category] == nil {
		pl.newLabels[category] = map[string]bool{}
	}
	pl.newLabels[category][value] = true
}

func (pl *planner) labelItems() []Item {
	// File-declared labels are defined even when no record uses them.
	for cat, values := range pl.f.Labels {
		for _, v := range values {
			pl.useLabel(cat, v)
		}
	}
	var items []Item
	for _, cat := range domain.Categories {
		added := pl.newLabels[cat]
		if len(added) == 0 {
			continue
		}
		// New values in file order: the file's list first, then as records use them.
		var ordered []string
		seen, records := map[string]bool{}, map[string]int{}
		push := func(v string) {
			if added[v] && !seen[v] {
				seen[v] = true
				ordered = append(ordered, v)
			}
		}
		for _, v := range pl.f.Labels[cat] {
			push(v)
		}
		for _, c := range pl.f.Competitors {
			push(c.Labels()[cat])
			records[c.Labels()[cat]]++
		}
		for _, e := range pl.f.Events {
			push(e.Labels[cat])
			records[e.Labels[cat]]++
		}
		values := append(append([]string{}, pl.labels[cat]...), ordered...)
		var changes []FieldChange
		var defined []NewLabel
		for _, v := range ordered {
			changes = append(changes, FieldChange{Field: "value", To: v})
			defined = append(defined, NewLabel{Value: v, Records: records[v]})
		}
		if pl.p.NewLabels == nil {
			pl.p.NewLabels = map[string][]NewLabel{}
		}
		pl.p.NewLabels[cat] = defined
		items = append(items, Item{Kind: "labels", Key: cat, Name: cat + " labels", Action: Change, Changes: changes,
			cmd: &domain.LabelsSet{Category: cat, Values: values}})
	}
	return items
}

// invalid returns the validation problems of a record as an error item.
func (pl *planner) invalid(kind, key, name string) (Item, bool) {
	msgs := pl.problems[kind+"/"+key]
	if len(msgs) == 0 {
		return Item{}, false
	}
	return Item{Kind: kind, Key: key, Name: name, Action: Error, Reason: strings.Join(msgs, "; ")}, true
}

func (pl *planner) rings() error {
	// The rings as they are once the file's rings so far are applied, for
	// their names: no two rings have one (13.2).
	rings, err := domain.ListRings(pl.q)
	if err != nil {
		return err
	}
	prevKey := ""
	for _, r := range pl.f.Rings {
		key := string(r.Key)
		if it, bad := pl.invalid("ring", key, r.Name); bad {
			pl.add(it)
			continue
		}
		id, err := domain.IDByKey(pl.q, "rings", key)
		if err != nil {
			return err
		}
		if err := domain.RingNameFree(rings, r.Name, id); err != nil {
			rej, ok := domain.IsRejection(err)
			if !ok {
				return err
			}
			pl.add(Item{Kind: "ring", Key: key, Name: r.Name, Action: Error, Reason: rej.Message})
			continue
		}
		pl.statuses["ring/"+key] = domain.StatusActive
		if id == "" {
			pl.add(Item{Kind: "ring", Key: key, Name: r.Name, Action: Create,
				Changes: []FieldChange{{Field: "name", To: r.Name}},
				cmd:     &domain.RingCreate{Key: key, Name: r.Name, Place: afterKey(prevKey)}})
			prevKey = key
			continue
		}
		at := slices.IndexFunc(rings, func(x domain.Ring) bool { return x.ID == id })
		cur := rings[at]
		rings[at].Name = r.Name
		upd := &domain.RingUpdate{ID: id}
		var changes []FieldChange
		if cur.Name != r.Name {
			upd.Name = &r.Name
			changes = append(changes, FieldChange{"name", cur.Name, r.Name})
		}
		if cur.Status != domain.StatusActive {
			s := domain.StatusActive
			upd.Status = &s
			changes = append(changes, FieldChange{"status", cur.Status, s})
		}
		pl.finishUpdate(Item{Kind: "ring", Key: key, Name: r.Name, existing: id}, changes, upd)
		prevKey = key
	}
	return nil
}

// finishUpdate adds a change or skip item for an existing record.
func (pl *planner) finishUpdate(it Item, changes []FieldChange, cmd domain.Command) {
	if len(changes) == 0 {
		it.Action, it.Reason = Skip, "unchanged"
		pl.add(it)
		return
	}
	it.Action, it.Changes, it.cmd = Change, changes, cmd
	pl.add(it)
}

func afterKey(key string) *domain.Place {
	if key == "" {
		return nil
	}
	return &domain.Place{AfterKey: key}
}

func (pl *planner) competitors() error {
	existing, err := domain.ListCompetitors(pl.q)
	if err != nil {
		return err
	}
	used := map[string]bool{} // the record keys the file uses for a competitor
	for _, c := range pl.f.Competitors {
		used[string(c.Key)] = true
	}
	for _, en := range pl.f.Entries {
		used[string(en.Competitor)] = true
	}
	resembled := pl.resembled(existing, used)
	taken := map[string]bool{} // the identifiers "same record" was said of
	for _, c := range pl.f.Competitors {
		key := string(c.Key)
		if it, bad := pl.invalid("competitor", key, c.Name); bad {
			pl.add(it)
			continue
		}
		id, err := domain.IDByKey(pl.q, "competitors", key)
		if err != nil {
			return err
		}
		if id == "" {
			// Resemblance: an existing competitor with the same normalised name (2.8).
			if like, ok := resembled[key]; ok {
				reason := ""
				switch pl.opts.Resolutions["competitor/"+key] {
				case Same:
					// Two records of the file are never made into one.
					if used[like.Key] || taken[like.ID] {
						reason = fmt.Sprintf("%q (%s) is another record of the file already; choose different record", like.Name, like.Key)
						break
					}
					id, taken[like.ID] = like.ID, true
				case Different:
				default:
					reason = fmt.Sprintf("resembles existing competitor %q (%s); say whether it is the same record", like.Name, like.Key)
				}
				if reason != "" {
					pl.add(Item{Kind: "competitor", Key: key, Name: c.Name, Action: Conflict, Reason: reason,
						Resembles: &Resemblance{Key: like.Key, Name: like.Name}})
					continue
				}
			}
		}
		pl.ids[key] = id
		for cat, v := range c.Labels() {
			pl.useLabel(cat, v)
		}
		if id == "" {
			pl.statuses["competitor/"+key] = domain.StatusActive
			pl.add(Item{Kind: "competitor", Key: key, Name: c.Name, Action: Create,
				Changes: competitorFields(domain.Competitor{}, c, true),
				cmd: &domain.CompetitorCreate{Key: key, Name: c.Name, Bib: string(c.Bib), Team: c.Team, Gender: c.Gender,
					AgeGroup: c.AgeGroup, Experience: c.Experience, Contact: c.Contact, PublicBibOnly: c.PublicBibOnly}})
			continue
		}
		cur, err := domain.GetCompetitor(pl.q, id)
		if err != nil {
			return err
		}
		// One retired stays so, as after a merge, and takes no entry.
		pl.statuses["competitor/"+key] = cur.Status
		changes := competitorFields(*cur, c, false)
		upd := &domain.CompetitorUpdate{ID: id}
		for _, ch := range changes {
			to := ch.To
			switch ch.Field {
			case "key":
				upd.Key = &to
			case "name":
				upd.Name = &to
			case "bib":
				upd.Bib = &to
			case "team":
				upd.Team = &to
			case domain.CategoryGender:
				upd.Gender = &to
			case domain.CategoryAgeGroup:
				upd.AgeGroup = &to
			case domain.CategoryExperience:
				upd.Experience = &to
			case "contact":
				upd.Contact = &to
			case "public-bib-only":
				b := c.PublicBibOnly
				upd.PublicBibOnly = &b
			}
		}
		pl.finishUpdate(Item{Kind: "competitor", Key: key, Name: c.Name, existing: id}, changes, upd)
	}
	return nil
}

// resembled gives, by record key, the competitor of the competition whom each new
// one of the file resembles, by name (2.8): the first new record of a name the
// first competitor whose key the file does not use, the second the second, and
// so on. One for whom none is left has the first of them, or of all when the
// file uses every one. No answer has a part in it, so that none changes whom
// another meant.
func (pl *planner) resembled(existing []domain.Competitor, used map[string]bool) map[string]domain.Competitor {
	there := map[string]bool{}
	byName := map[string][]domain.Competitor{} // those the file does not use first
	for _, inFile := range []bool{false, true} {
		for _, c := range existing {
			if used[c.Key] == inFile {
				there[c.Key] = true
				n := Normalize(c.Name)
				byName[n] = append(byName[n], c)
			}
		}
	}
	out := map[string]domain.Competitor{}
	count := map[string]int{} // the new records of a name so far
	for _, c := range pl.f.Competitors {
		key, n := string(c.Key), Normalize(c.Name)
		like := byName[n]
		if there[key] || len(like) == 0 || len(pl.problems["competitor/"+key]) > 0 {
			continue
		}
		i := count[n]
		count[n]++
		if i >= len(like) || used[like[i].Key] {
			i = 0
		}
		out[key] = like[i]
	}
	return out
}

// competitorFields lists the fields of the file's record that differ from
// the existing one; for a new record, every set field. A field the file
// leaves empty does not change an existing value: the format has no way to
// say "clear this", and a host export that omits a column must not wipe
// what the organizer entered.
func competitorFields(cur domain.Competitor, c compfile.Competitor, create bool) []FieldChange {
	var out []FieldChange
	field := func(name, from, to string) {
		if to == "" {
			return
		}
		if create || from != to {
			out = append(out, FieldChange{name, from, to})
		}
	}
	if !create && cur.Key != string(c.Key) {
		field("key", cur.Key, string(c.Key))
	}
	field("name", cur.Name, c.Name)
	field("bib", cur.Bib, string(c.Bib))
	field("team", cur.Team, c.Team)
	field(domain.CategoryGender, cur.Gender, c.Gender)
	field(domain.CategoryAgeGroup, cur.AgeGroup, c.AgeGroup)
	field(domain.CategoryExperience, cur.Experience, c.Experience)
	field("contact", cur.Contact, c.Contact)
	if (create && c.PublicBibOnly) || (!create && cur.PublicBibOnly != c.PublicBibOnly) {
		out = append(out, FieldChange{"public-bib-only", fmt.Sprint(cur.PublicBibOnly), fmt.Sprint(c.PublicBibOnly)})
	}
	return out
}

func (pl *planner) events() error {
	// Event order (design §8.2): within each ring the file's events are in
	// the order they run, and the walk is the one entries() makes within an
	// event. An existing event stays where it is when it is after the last
	// event that stayed; otherwise it is moved after the event before it in
	// the file. A new event, or one the file moves to this ring, goes after
	// the event before it in the file, or before the ring's next event of the
	// file when it is the first, or at the end. Events not in the file keep
	// their places.
	order := map[string]*orderWalk{}
	for _, e := range pl.f.Events {
		rk := string(e.Ring)
		if order[rk] == nil {
			order[rk] = &orderWalk{there: pl.inGroup("SELECT count(*) FROM events e JOIN rings g ON e.ring_id=g.id WHERE g.key=? AND e.key=?", rk)}
		}
		order[rk].keys = append(order[rk].keys, string(e.Key))
	}
	for _, e := range pl.f.Events {
		key := string(e.Key)
		if it, bad := pl.invalid("event", key, e.Name); bad {
			pl.add(it)
			continue
		}
		ringKey := string(e.Ring)
		if reason, err := pl.lacking("ring", ringKey); err != nil {
			return err
		} else if reason != "" {
			pl.add(Item{Kind: "event", Key: key, Name: e.Name, Action: Error, Reason: reason})
			continue
		}
		for cat, v := range e.Labels {
			pl.useLabel(cat, v)
		}
		id, err := domain.IDByKey(pl.q, "events", key)
		if err != nil {
			return err
		}
		ro := order[ringKey]
		if id == "" {
			place, err := ro.place(key)
			if err != nil {
				return err
			}
			changes := []FieldChange{{Field: "name", To: e.Name}, {Field: "ring", To: ringKey}, {Field: "ruleset", To: e.Ruleset.String()}}
			if e.Style != "" {
				changes = append(changes, FieldChange{Field: "style", To: e.Style})
			}
			for _, cat := range slices.Sorted(maps.Keys(e.Labels)) {
				changes = append(changes, FieldChange{Field: cat, To: e.Labels[cat]})
			}
			if e.Pairing != nil {
				changes = append(changes, FieldChange{Field: "pairing", To: fmt.Sprint(*e.Pairing)})
			}
			pl.statuses["event/"+key] = domain.StatusActive
			pl.add(Item{Kind: "event", Key: key, Name: e.Name, Action: Create, Changes: changes,
				cmd: &domain.EventCreate{Key: key, Name: e.Name, RingKey: ringKey, Ruleset: e.Ruleset, Style: e.Style,
					Labels: copyLabels(e.Labels), PairingAllowed: e.Pairing, Place: place}})
			ro.anchor = key
			continue
		}
		cur, err := domain.GetEvent(pl.q, id)
		if err != nil {
			return err
		}
		curRing, err := domain.GetRing(pl.q, cur.RingID)
		if err != nil {
			return err
		}
		moving := curRing.Key != ringKey
		stays := !moving && (ro.lastStay == "" || cur.Order > ro.lastStay)
		upd := &domain.EventUpdate{ID: id}
		var changes []FieldChange
		if cur.Name != e.Name {
			upd.Name = &e.Name
			changes = append(changes, FieldChange{"name", cur.Name, e.Name})
		}
		if moving {
			upd.RingKey = ringKey
			changes = append(changes, FieldChange{"ring", curRing.Key, ringKey})
		}
		if cur.Ruleset != e.Ruleset {
			has, err := domain.RoutinesHaveInputs(pl.q, id)
			if err != nil {
				return err
			}
			if has {
				pl.add(Item{Kind: "event", Key: key, Name: e.Name, Action: Conflict, existing: id,
					Reason: fmt.Sprintf("changes the ruleset from %s to %s, but routines in this event have inputs; change it in the organizer app", cur.Ruleset, e.Ruleset)})
				ro.left(key, cur.Order, stays)
				continue
			}
			r := e.Ruleset
			upd.Ruleset = &r
			changes = append(changes, FieldChange{"ruleset", cur.Ruleset.String(), e.Ruleset.String()})
		}
		if e.Style != "" && cur.Style != e.Style {
			upd.Style = &e.Style
			changes = append(changes, FieldChange{"style", cur.Style, e.Style})
		}
		if merged, changed := mergeLabels(cur.Labels, e.Labels); changed {
			upd.Labels = &merged
			for _, cat := range domain.Categories {
				if v, ok := e.Labels[cat]; ok && v != "" && cur.Labels[cat] != v {
					changes = append(changes, FieldChange{cat, cur.Labels[cat], v})
				}
			}
		}
		if e.Pairing != nil && *e.Pairing != cur.PairingAllowed {
			upd.PairingAllowed = e.Pairing
			changes = append(changes, FieldChange{"pairing", fmt.Sprint(cur.PairingAllowed), fmt.Sprint(*e.Pairing)})
		}
		if cur.Status != domain.StatusActive {
			s := domain.StatusActive
			upd.Status = &s
			changes = append(changes, FieldChange{"status", cur.Status, s})
		}
		if !stays {
			if upd.Place, err = ro.place(key); err != nil {
				return err
			}
			changes = append(changes, orderChange(upd.Place)...)
			// Moving the event a ring is on needs the organizer's confirmation
			// and tells its head judge (13.4), which a batch cannot do.
			live, err := pl.onFloor(cur)
			if err != nil {
				return err
			}
			if live {
				pl.add(Item{Kind: "event", Key: key, Name: e.Name, Action: Conflict, existing: id, Changes: changes,
					Reason: fmt.Sprintf("the event is on the floor in %s now; move it in the organizer app, or import again once the ring has moved on (13.4)", curRing.Name)})
				continue
			}
		}
		pl.statuses["event/"+key] = domain.StatusActive
		pl.finishUpdate(Item{Kind: "event", Key: key, Name: e.Name, existing: id}, changes, upd)
		ro.left(key, cur.Order, stays)
		ro.anchor = key
	}
	return nil
}

// onFloor reports whether one of the event's entries is its ring's current
// entry, or in its current pair.
func (pl *planner) onFloor(ev *domain.Event) (bool, error) {
	current, err := domain.CurrentEntries(pl.q, ev.RingID)
	if err != nil {
		return false, err
	}
	for _, id := range current {
		en, err := domain.GetEntry(pl.q, id)
		if err != nil {
			return false, err
		}
		if en != nil && en.EventID == ev.ID {
			return true, nil
		}
	}
	return false, nil
}

func copyLabels(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

// mergeLabels applies the file's set label values over the existing ones.
func mergeLabels(cur, file map[string]string) (map[string]string, bool) {
	merged := copyLabels(cur)
	changed := false
	for cat, v := range file {
		if v != "" && merged[cat] != v {
			merged[cat] = v
			changed = true
		}
	}
	return merged, changed
}

func (pl *planner) entries() error {
	match, err := pl.matchEntries()
	if err != nil {
		return err
	}
	// Running order (design §8.2): within each event the file's entries are in
	// running order. Walking them, an existing entry stays where it is when
	// it is after the last entry that stayed; otherwise it is moved after
	// the entry before it in the file. A new entry, or one the file moves to
	// this event, goes after the entry before it in the file, or before the
	// event's next entry of the file when it is the first, or at the end.
	// Entries not in the file keep their places.
	order := map[string]*orderWalk{}
	for _, en := range pl.f.Entries {
		ek := string(en.Event)
		if order[ek] == nil {
			event, err := domain.IDByKey(pl.q, "events", ek)
			if err != nil {
				return err
			}
			order[ek] = &orderWalk{there: func(key string) (string, error) {
				if e := match[key]; e != nil && e.EventID == event {
					return e.Key, nil
				}
				return "", nil
			}}
		}
		order[ek].keys = append(order[ek].keys, string(en.Key))
	}
	moved := map[string]bool{} // the identifiers of the entries moved to another event so far
	// taken says why a competitor cannot have the entry in an event: they have
	// another one there, which the records before it do not move away.
	taken := func(eventKey, compKey string) (string, error) {
		other, err := pl.entryOf(eventKey, compKey)
		if err != nil || other == nil || moved[other.ID] {
			return "", err
		}
		return fmt.Sprintf("the competitor already has another entry in the event, %q", other.Key), nil
	}
	for _, en := range pl.f.Entries {
		key := string(en.Key)
		if it, bad := pl.invalid("entry", key, key); bad {
			pl.add(it)
			continue
		}
		eventKey, compKey := string(en.Event), string(en.Competitor)
		reason, err := pl.lacking("event", eventKey)
		if err == nil && reason == "" {
			reason, err = pl.lacking("competitor", compKey)
		}
		if err != nil {
			return err
		}
		if reason != "" {
			pl.add(Item{Kind: "entry", Key: key, Name: key, Action: Error, Reason: reason})
			continue
		}
		cur := match[key]
		eo := order[eventKey]
		declared := en.Declared.Strings()
		if cur == nil {
			if reason, err := taken(eventKey, compKey); err != nil {
				return err
			} else if reason != "" {
				pl.add(Item{Kind: "entry", Key: key, Name: key, Action: Error, Reason: reason})
				continue
			}
			changes := []FieldChange{{Field: "event", To: eventKey}, {Field: "competitor", To: compKey}}
			if declared != nil {
				changes = append(changes, FieldChange{Field: "declared", To: joinDeclared(declared)})
			}
			place, err := eo.place(key)
			if err != nil {
				return err
			}
			pl.add(Item{Kind: "entry", Key: key, Name: key, Action: Create, Changes: changes,
				cmd: &domain.EntryCreate{Key: key, EventKey: eventKey, CompetitorKey: compKey, Declared: declared, Place: place}})
			eo.anchor = key
			continue
		}
		id := cur.ID
		curEvent, err := domain.GetEvent(pl.q, cur.EventID)
		if err != nil {
			return err
		}
		compID, err := pl.competitorID(compKey)
		if err != nil {
			return err
		}
		if cur.CompetitorID != compID {
			curComp, err := domain.GetCompetitor(pl.q, cur.CompetitorID)
			if err != nil {
				return err
			}
			pl.add(Item{Kind: "entry", Key: key, Name: key, Action: Error, existing: id,
				Reason: fmt.Sprintf("the existing entry %q belongs to competitor %q, not %q; an entry cannot change competitor", key, curComp.Key, compKey)})
			continue
		}
		upd := &domain.EntryUpdate{ID: id}
		var changes []FieldChange
		if cur.Key != key {
			upd.Key = &key
			changes = append(changes, FieldChange{"key", cur.Key, key})
		}
		moving := curEvent.Key != eventKey
		if moving {
			if reason, err := taken(eventKey, compKey); err != nil {
				return err
			} else if reason != "" {
				pl.add(Item{Kind: "entry", Key: key, Name: key, Action: Error, existing: id, Reason: reason})
				continue
			}
			upd.EventKey = eventKey
			changes = append(changes, FieldChange{"event", curEvent.Key, eventKey})
		}
		if en.Declared != nil && joinDeclared(cur.Declared) != joinDeclared(declared) {
			d := declared
			if d == nil {
				d = []string{}
			}
			upd.Declared = &d
			changes = append(changes, FieldChange{"declared", joinDeclared(cur.Declared), joinDeclared(declared)})
		}
		if cur.Status != domain.StatusActive {
			s := domain.StatusActive
			upd.Status = &s
			changes = append(changes, FieldChange{"status", cur.Status, s})
		}
		stays := !moving && (eo.lastStay == "" || cur.Order > eo.lastStay)
		if !stays {
			if upd.Place, err = eo.place(key); err != nil {
				return err
			}
			changes = append(changes, orderChange(upd.Place)...)
		}
		if len(changes) > 0 {
			has, err := domain.RoutineHasInputs(pl.q, id)
			if err != nil {
				return err
			}
			routine, err := domain.GetRoutine(pl.q, id)
			if err != nil {
				return err
			}
			switch {
			case has && (moving || upd.Declared != nil):
				pl.add(Item{Kind: "entry", Key: key, Name: key, Action: Conflict, existing: id, Changes: changes,
					Reason: "the routine has inputs; changes to its event or declared content are not imported (2.6)"})
				eo.left(cur.Key, cur.Order, stays)
				continue
			case routine != nil && routine.State == domain.RoutinePublished && moving:
				pl.add(Item{Kind: "entry", Key: key, Name: key, Action: Conflict, existing: id, Changes: changes,
					Reason: "the routine has a published result; moving it changes rankings and needs confirmation in the organizer app (13.6)"})
				eo.left(cur.Key, cur.Order, stays)
				continue
			}
		}
		pl.finishUpdate(Item{Kind: "entry", Key: key, Name: key, existing: id}, changes, upd)
		moved[id] = moving
		eo.left(key, cur.Order, stays)
		eo.anchor = key
	}
	return nil
}

// matchEntries gives, by record key, the entry of the competition that each of the
// file's is: the one with its key, or else the one its competitor has in its
// event, of which there can be only one, unless the file lists that one under
// its own key (2.6).
func (pl *planner) matchEntries() (map[string]*domain.Entry, error) {
	listed := map[string]bool{}
	for _, en := range pl.f.Entries {
		listed[string(en.Key)] = true
	}
	match := map[string]*domain.Entry{}
	for _, en := range pl.f.Entries {
		key := string(en.Key)
		id, err := domain.IDByKey(pl.q, "entries", key)
		if err != nil {
			return nil, err
		}
		if id != "" {
			if match[key], err = domain.GetEntry(pl.q, id); err != nil {
				return nil, err
			}
			continue
		}
		e, err := pl.entryOf(string(en.Event), string(en.Competitor))
		if err != nil {
			return nil, err
		}
		if e != nil && !listed[e.Key] {
			match[key] = e
		}
	}
	return match, nil
}

// competitorID is the identifier of the competitor a record key of the file
// names, "" for one that is not in the competition. One that the file does not
// list, or whose own record is not imported, is found by the key.
func (pl *planner) competitorID(key string) (string, error) {
	if id, matched := pl.ids[key]; matched {
		return id, nil
	}
	return domain.IDByKey(pl.q, "competitors", key)
}

// entryOf is the entry that a competitor of the file has in an event now, before
// the import, or nil.
func (pl *planner) entryOf(eventKey, compKey string) (*domain.Entry, error) {
	competitor, err := pl.competitorID(compKey)
	if err != nil {
		return nil, err
	}
	var id string
	err = pl.q.QueryRow("SELECT e.id FROM entries e JOIN events g ON e.event_id=g.id WHERE g.key=? AND e.competitor_id=?", eventKey, competitor).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return domain.GetEntry(pl.q, id)
}

// orderWalk tracks the walk over the file's records of one group in the
// file's order: one event's entries, or one ring's events.
type orderWalk struct {
	keys     []string // the group's records in file order
	anchor   string   // the previous file record in its place (the key it has by then), "" at the start
	lastStay string   // current order key of the last existing record that stays
	// there gives the key that a record of the file has now, before the import,
	// when it is in the group, else "". An entry that takes another key has the
	// old one until its own turn.
	there func(key string) (string, error)
}

// inGroup is an orderWalk's there for one group: query counts the records with
// the group's key and the record's.
func (pl *planner) inGroup(query, group string) func(key string) (string, error) {
	return func(key string) (string, error) {
		var n int
		if err := pl.q.QueryRow(query, group, key).Scan(&n); err != nil || n == 0 {
			return "", err
		}
		return key, nil
	}
}

// left records a record that the import leaves where it is, for the records
// after it to be placed against when it stays in its place in the file's order.
// One that is left although the file has it elsewhere is passed over, like a
// record that is not in the file.
func (w *orderWalk) left(key, order string, stays bool) {
	if stays {
		w.anchor, w.lastStay = key, order
	}
}

// place says where a record that is new to its group, or out of order in it,
// goes: after the record before it in the file, or before the first later
// record of the file that is in the group already, or (nil) at the end.
func (w *orderWalk) place(key string) (*domain.Place, error) {
	if w.anchor != "" {
		return &domain.Place{AfterKey: w.anchor}, nil
	}
	for _, k := range w.keys[slices.Index(w.keys, key)+1:] {
		if now, err := w.there(k); err != nil {
			return nil, err
		} else if now != "" {
			return &domain.Place{BeforeKey: now}, nil
		}
	}
	return nil, nil
}

// orderChange is a move as the preview shows it. Without a place there is none
// to show: the change of ring or event itself puts the record at the end.
func orderChange(p *domain.Place) []FieldChange {
	switch {
	case p == nil:
		return nil
	case p.AfterKey != "":
		return []FieldChange{{"order", "", "after " + p.AfterKey}}
	default:
		return []FieldChange{{"order", "", "before " + p.BeforeKey}}
	}
}

// lacking says why a record cannot have the ring, event or competitor it
// names: it will not be there after the import, or be there but retired,
// which takes no event or entry (13.2, 13.5). It is empty for one that will be
// there and active. One that the file does not list, or whose own import
// failed, stays as it is in the competition.
func (pl *planner) lacking(kind, key string) (string, error) {
	status, imported := pl.statuses[kind+"/"+key]
	if !imported {
		if err := pl.q.QueryRow("SELECT status FROM "+kind+"s WHERE key=?", key).Scan(&status); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	switch {
	case status == domain.StatusActive:
		return "", nil
	case status == "":
		return fmt.Sprintf("depends on %s %q, which is not imported", kind, key), nil
	case kind == "competitor":
		return fmt.Sprintf("depends on competitor %q, who is retired", key), nil
	}
	return fmt.Sprintf("depends on %s %q, which is retired", kind, key), nil
}

func joinDeclared(sections []string) string {
	if sections == nil {
		return ""
	}
	return strings.Join(sections, " | ")
}
