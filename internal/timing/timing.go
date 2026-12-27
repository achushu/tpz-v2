// Package timing derives start-time estimates and timing statistics from
// the log (Requirement 26, design §9.2): nothing is recorded for it; every
// measurement is an interval between log entries the store already holds,
// taken on the server's monotonic clock, with wall-clock times only to
// place pauses and breaks and to label the page.
package timing

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// Settings the organizer sets (26.4, 26.9).
const (
	SettingDefaultCycleSeconds = "default_cycle_seconds"
	SettingOutlierSeconds      = "timing_outlier_seconds"
	DefaultCycle               = 150 * time.Second
	DefaultOutlier             = 15 * time.Minute
)

// clashGap is the least time a competitor needs between the end of a routine
// in one ring and the start of the next in another (26.12).
const clashGap = 10 * time.Minute

// Measurement is one routine's cycle (26.2), with what it is grouped by.
type Measurement struct {
	Entry      string `json:"entry"`
	Competitor string `json:"competitor"`
	Event      string `json:"event"`
	EventName  string `json:"event_name"`
	Ring       string `json:"ring"`
	RingName   string `json:"ring_name"`
	Experience string `json:"experience,omitempty"`
	Style      string `json:"style,omitempty"`
	Ruleset    string `json:"ruleset"`
	Paired     bool   `json:"paired"`
	// Changeover marks the first unpaired routine of its event in the ring
	// (26.3); its cycle is also the ring's changeover into the event.
	Changeover bool `json:"changeover"`
	// Cycle is the time since the previous first publication in the ring
	// outside this routine's pair; zero with NoCycle for the ring's first.
	Cycle   time.Duration `json:"cycle"`
	NoCycle bool          `json:"no_cycle,omitempty"`
	// Duration and Remainder are the split where the routine was timed (26.8).
	Duration  *time.Duration `json:"duration,omitempty"`
	Remainder *time.Duration `json:"remainder,omitempty"`
	Published time.Time      `json:"published"`
	Seq       int64          `json:"seq"`
	// Excluded names why the measurement is left out of statistics and
	// estimates: pause, break, outlier (26.9).
	Excluded string `json:"excluded,omitempty"`
}

// Stats summarise a group of cycles (26.8).
type Stats struct {
	Group  string        `json:"group"`
	Key    string        `json:"key"`
	Count  int           `json:"count"`
	Mean   time.Duration `json:"mean"`
	Median time.Duration `json:"median"`
	Min    time.Duration `json:"min"`
	Max    time.Duration `json:"max"`
	Spread time.Duration `json:"spread"`
	// Timed routines' split: mean duration and mean remainder.
	Timed         int           `json:"timed"`
	MeanDuration  time.Duration `json:"mean_duration"`
	MeanRemainder time.Duration `json:"mean_remainder"`
}

// Estimate is one upcoming entry's or event's start with its basis (26.5).
// Start is left out where the ring's times count from nothing.
type Estimate struct {
	Entry      string    `json:"entry,omitempty"`
	Competitor string    `json:"competitor,omitempty"`
	Event      string    `json:"event"`
	EventName  string    `json:"event_name"`
	Start      time.Time `json:"start,omitzero"`
	Basis      string    `json:"basis"`
	Samples    int       `json:"samples"`
	Paired     bool      `json:"paired,omitempty"`
	Changeover bool      `json:"changeover,omitempty"`
	// Length is how long an event takes, without breaks (26.13).
	Length time.Duration `json:"length,omitempty"`
}

// RingEstimate is a ring's timeline (26.1). From is the instant its times
// count from; without one it has lengths and no times (26.13). Length is the
// time from there to its finish.
type RingEstimate struct {
	Ring        string         `json:"ring"`
	RingName    string         `json:"ring_name"`
	From        *time.Time     `json:"from,omitempty"`
	Length      time.Duration  `json:"length"`
	FloorFinish *time.Time     `json:"floor_finish,omitempty"`
	Entries     []Estimate     `json:"entries"`
	Events      []Estimate     `json:"events"`
	Finish      *time.Time     `json:"finish,omitempty"`
	Breaks      []domain.Break `json:"breaks,omitempty"`
	turns       []turn
}

// turn is one competitor's time on a ring's floor, on it now or estimated.
type turn struct {
	entry      string
	competitor string // the identifier: two competitors can share a name
	ring       string
	ringName   string
	event      string // its name
	from, to   time.Time
	onFloor    bool
}

// Clash says of an entry that its competitor is due in another ring too close
// to it (26.12), and where and when. Each of the two entries has its own.
type Clash struct {
	Entry     string    `json:"entry"`
	RingName  string    `json:"ring_name"`
	EventName string    `json:"event_name"`
	Start     time.Time `json:"start"`
	OnFloor   bool      `json:"on_floor,omitempty"`
}

// Page is the timing page (26.1, 26.5, 26.8, 26.9).
type Page struct {
	At           time.Time      `json:"at"`
	Measurements []Measurement  `json:"measurements"`
	Excluded     int            `json:"excluded"`
	Statistics   []Stats        `json:"statistics"`
	Estimates    []RingEstimate `json:"estimates"`
	Clashes      []Clash        `json:"clashes"`
	DefaultCycle time.Duration  `json:"default_cycle"`
	Outlier      time.Duration  `json:"outlier"`
}

type publication struct {
	entry string
	ring  string
	seq   int64
	stamp store.Stamp
	pair  map[string]bool // the entries of its pair, when paired
	timed *time.Duration
}

type interval struct{ from, to time.Time }

func (iv interval) overlaps(a, b time.Time) bool {
	if iv.to.IsZero() {
		return !b.Before(iv.from)
	}
	return a.Before(iv.to) && b.After(iv.from)
}

// Build computes the page from the log and the current state.
func Build(ctx context.Context, s *store.Store, now time.Time) (*Page, error) {
	entries, err := s.Entries(ctx, 0, 0)
	if err != nil {
		return nil, err
	}
	page := &Page{At: now, DefaultCycle: DefaultCycle, Outlier: DefaultOutlier}
	err = s.View(ctx, store.Requests, func(tx *sql.Tx) error { return page.build(tx, entries, now) })
	return page, err
}

func (page *Page) build(q domain.DB, log []store.Entry, now time.Time) error {
	comp, err := domain.GetCompetition(q)
	if err != nil {
		return err
	}
	var settings domain.Settings
	inSetup := true
	if comp != nil {
		settings, inSetup = comp.Settings, comp.Status == domain.StatusSetup
		if v, ok := comp.Settings[SettingDefaultCycleSeconds].(float64); ok && v > 0 {
			page.DefaultCycle = time.Duration(v * float64(time.Second))
		}
		if v, ok := comp.Settings[SettingOutlierSeconds].(float64); ok && v > 0 {
			page.Outlier = time.Duration(v * float64(time.Second))
		}
	}
	// A reset competition starts its timing over (13.10): only what was
	// logged after the latest reset is measured.
	for i := len(log) - 1; i >= 0; i-- {
		if log[i].Kind == domain.KindCompetitionReset {
			log = log[i+1:]
			break
		}
	}
	// Pairs ever formed: a routine is "paired" when a pair held it.
	pairs := map[string]map[string]bool{}
	rows, err := q.Query("SELECT entry_a, entry_b FROM pairs")
	if err != nil {
		return err
	}
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			rows.Close()
			return err
		}
		pairs[a] = map[string]bool{a: true, b: true}
		pairs[b] = map[string]bool{a: true, b: true}
	}
	rows.Close()
	// Pauses, from the competition's status changes.
	var pauses []interval
	for _, e := range log {
		if e.Kind != "competition.status" {
			continue
		}
		var p struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(e.Payload, &p) != nil {
			continue
		}
		if p.Status == domain.StatusPaused {
			pauses = append(pauses, interval{from: e.Stamp.Wall})
		} else if n := len(pauses); n > 0 && pauses[n-1].to.IsZero() {
			pauses[n-1].to = e.Stamp.Wall
		}
	}
	// First publications, in log order.
	var pubs []publication
	for _, e := range log {
		if e.Kind != "publish" {
			continue
		}
		var p struct {
			Entry  string `json:"entry"`
			Ring   string `json:"ring"`
			Record *struct {
				Seq        int    `json:"seq"`
				DurationMS *int64 `json:"duration_ms"`
			} `json:"record"`
			Both *struct {
				Entry string `json:"entry"`
			} `json:"both"`
			BothRecord *struct {
				Seq        int    `json:"seq"`
				DurationMS *int64 `json:"duration_ms"`
			} `json:"both_record"`
		}
		if json.Unmarshal(e.Payload, &p) != nil || p.Record == nil {
			continue
		}
		add := func(entry string, seq int, ms *int64) {
			if seq != 1 {
				return // a republished correction is not a cycle (26.2)
			}
			pub := publication{entry: entry, ring: p.Ring, seq: e.Seq, stamp: e.Stamp, pair: pairs[entry]}
			if p.Both != nil && pub.pair == nil {
				pub.pair = map[string]bool{p.Entry: true, p.Both.Entry: true}
			}
			if ms != nil {
				d := time.Duration(*ms) * time.Millisecond
				pub.timed = &d
			}
			pubs = append(pubs, pub)
		}
		add(p.Entry, p.Record.Seq, p.Record.DurationMS)
		if p.Both != nil && p.BothRecord != nil {
			add(p.Both.Entry, p.BothRecord.Seq, p.BothRecord.DurationMS)
		}
	}
	// Attributes. A list that cannot be read fails the page: estimates from
	// part of the competition would look like estimates of all of it.
	ringNames := map[string]string{}
	rings, err := domain.ListRings(q)
	if err != nil {
		return err
	}
	for _, r := range rings {
		ringNames[r.ID] = r.Name
	}
	events := map[string]domain.Event{}
	eventList, err := domain.ListEvents(q, "")
	if err != nil {
		return err
	}
	for _, ev := range eventList {
		events[ev.ID] = ev
	}
	competitors := map[string]domain.Competitor{}
	competitorList, err := domain.ListCompetitors(q)
	if err != nil {
		return err
	}
	for _, c := range competitorList {
		competitors[c.ID] = c
	}
	breaks := map[string][]domain.Break{}
	for id := range ringNames {
		if breaks[id], err = domain.ListBreaks(q, id); err != nil {
			return err
		}
	}
	// Measurements: per ring, the previous first publication outside the pair.
	byRing := map[string][]publication{}
	seenEvent := map[string]bool{} // ring/event with an unpaired routine seen
	for _, pub := range pubs {
		entry, _ := domain.GetEntry(q, pub.entry)
		if entry == nil {
			continue
		}
		ev := events[entry.EventID]
		ring := pub.ring
		if ring == "" {
			ring = ev.RingID
		}
		comp := competitors[entry.CompetitorID]
		mm := Measurement{Entry: pub.entry, Competitor: comp.Name, Event: ev.ID, EventName: ev.Name, Ring: ring, RingName: ringNames[ring],
			Style: ev.Style, Ruleset: fmt.Sprintf("%s/%d", ev.Ruleset.ID, ev.Ruleset.Version), Paired: pub.pair != nil,
			Published: pub.stamp.Wall, Seq: pub.seq}
		mm.Experience = ev.Labels[domain.CategoryExperience]
		if mm.Experience == "" {
			mm.Experience = comp.Experience
		}
		if !mm.Paired && !seenEvent[ring+"/"+ev.ID] {
			mm.Changeover = true
			seenEvent[ring+"/"+ev.ID] = true
		}
		var prev *publication
		for i := len(byRing[ring]) - 1; i >= 0; i-- {
			if pub.pair == nil || !pub.pair[byRing[ring][i].entry] {
				prev = &byRing[ring][i]
				break
			}
		}
		if prev == nil {
			mm.NoCycle = true
		} else {
			d, _ := pub.stamp.Since(prev.stamp)
			mm.Cycle = d
			if pub.timed != nil {
				t := *pub.timed
				r := d - t
				mm.Duration, mm.Remainder = &t, &r
			}
			for _, pz := range pauses {
				if pz.overlaps(prev.stamp.Wall, pub.stamp.Wall) {
					mm.Excluded = "pause"
				}
			}
			for _, b := range breaks[ring] {
				if (interval{from: b.From, to: b.From.Add(b.For)}).overlaps(prev.stamp.Wall, pub.stamp.Wall) {
					mm.Excluded = "break"
				}
			}
			if mm.Excluded == "" && d > page.Outlier {
				mm.Excluded = "outlier"
			}
			if mm.Excluded != "" {
				page.Excluded++
			}
		}
		byRing[ring] = append(byRing[ring], pub)
		page.Measurements = append(page.Measurements, mm)
	}
	page.Statistics = statistics(page.Measurements)
	for _, r := range rings {
		if r.Status != domain.StatusActive {
			continue
		}
		est, err := page.estimate(q, r, domain.PlannedStartOf(settings, r.ID), inSetup, competitors, byRing[r.ID], breaks[r.ID], now)
		if err != nil {
			return err
		}
		page.Estimates = append(page.Estimates, *est)
	}
	page.Clashes = clashes(page.Estimates)
	return nil
}

// clashes finds the turns of one competitor in two rings that overlap or have
// less than clashGap between them.
func clashes(rings []RingEstimate) []Clash {
	var out []Clash
	seen := map[string][]turn{}
	for _, r := range rings {
		for _, b := range r.turns {
			for _, a := range seen[b.competitor] {
				if a.ring != b.ring && b.from.Sub(a.to) < clashGap && a.from.Sub(b.to) < clashGap {
					out = append(out, a.with(b), b.with(a))
				}
			}
			seen[b.competitor] = append(seen[b.competitor], b)
		}
	}
	return out
}

// with is the clash of a turn with another, as the first one's entry shows it.
func (a turn) with(b turn) Clash {
	return Clash{Entry: a.entry, RingName: b.ringName, EventName: b.event, Start: b.from, OnFloor: b.onFloor}
}

// ---- statistics (26.8) ----

func statistics(ms []Measurement) []Stats {
	groups := []struct {
		name string
		key  func(Measurement) string
	}{
		{"overall", func(Measurement) string { return "all" }},
		{"experience", func(m Measurement) string { return m.Experience }},
		{"style", func(m Measurement) string { return m.Style }},
		{"ruleset", func(m Measurement) string { return m.Ruleset }},
		{"ring", func(m Measurement) string { return m.RingName }},
		{"event", func(m Measurement) string { return m.EventName }},
		{"pairing", func(m Measurement) string {
			if m.Paired {
				return "paired"
			}
			return "single"
		}},
		{"position", func(m Measurement) string {
			if m.Changeover {
				return "changeover"
			}
			return "within-event"
		}},
	}
	var out []Stats
	for _, g := range groups {
		buckets := map[string][]Measurement{}
		var keys []string
		for _, m := range ms {
			if m.NoCycle || m.Excluded != "" {
				continue
			}
			k := g.key(m)
			if k == "" {
				k = "(none)"
			}
			if _, ok := buckets[k]; !ok {
				keys = append(keys, k)
			}
			buckets[k] = append(buckets[k], m)
		}
		sort.Strings(keys)
		for _, k := range keys {
			st := summarise(buckets[k])
			st.Group, st.Key = g.name, k
			out = append(out, st)
		}
	}
	return out
}

func summarise(ms []Measurement) Stats {
	st := Stats{Count: len(ms)}
	var sum, dsum, rsum time.Duration
	cycles := make([]time.Duration, 0, len(ms))
	for i, m := range ms {
		cycles = append(cycles, m.Cycle)
		sum += m.Cycle
		if i == 0 || m.Cycle < st.Min {
			st.Min = m.Cycle
		}
		if m.Cycle > st.Max {
			st.Max = m.Cycle
		}
		if m.Duration != nil {
			st.Timed++
			dsum += *m.Duration
			rsum += *m.Remainder
		}
	}
	if len(ms) > 0 {
		st.Mean = sum / time.Duration(len(ms))
		st.Median = median(cycles)
		st.Spread = st.Max - st.Min
	}
	if st.Timed > 0 {
		st.MeanDuration, st.MeanRemainder = dsum/time.Duration(st.Timed), rsum/time.Duration(st.Timed)
	}
	return st
}

func median(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// ---- estimates (26.1, 26.4, 26.5, 26.7, 26.13) ----

// seed is the typical cycle for a ruleset before an event has any of its own
// (26.4), by the experience level. A taiji style takes one time at every level.
type seed struct {
	name         string
	levels       map[string]time.Duration
	other, taiji time.Duration
}

// seeds are the typical cycles by ruleset, whatever its version. How they were
// measured, and how far to trust each, is in time-estimate-seeding-design.md.
var seeds = map[string]seed{
	"uswu-ten-point": {
		name:   "USWU",
		levels: map[string]time.Duration{"Beginner": 105 * time.Second, "Intermediate": 140 * time.Second, "Advanced": 135 * time.Second},
		other:  125 * time.Second, taiji: 245 * time.Second,
	},
	"iwuf-2024-ab": {
		name:   "IWUF without difficulty",
		levels: map[string]time.Duration{"Beginner": 120 * time.Second, "Intermediate": 130 * time.Second, "Advanced": 155 * time.Second},
		other:  150 * time.Second, taiji: 300 * time.Second,
	},
	"iwuf-2024": {name: "IWUF with difficulty", other: 175 * time.Second, taiji: 300 * time.Second},
}

var taijiStyles = []string{"taijiquan", "taijijian", "taijishan"}

// seedWeight is how many cycles of an event's own the seed counts as.
const seedWeight = 3

// typical is the seed's cycle for a level and style, and its basis in words.
func (s seed) typical(level, style string) (time.Duration, string) {
	if slices.Contains(taijiStyles, style) {
		return s.taiji, "typical for " + s.name + " taiji"
	}
	if d, ok := s.levels[level]; ok {
		return d, "typical for " + s.name + " " + level
	}
	return s.other, "typical for " + s.name
}

// expected is the expected cycle of a routine of an event (26.4): the median of
// the event's own cycles and of seedWeight copies of the typical one, or of the
// default cycle for a ruleset that has none. With it go what it rests on and
// how many cycles were measured (26.5). An event's first cycle, its changeover,
// is not used, since it may hold more than the routine.
func (page *Page) expected(ev domain.Event, level string, paired bool) (time.Duration, string, int) {
	d, basis := page.DefaultCycle, "default cycle time"
	if s, ok := seeds[ev.Ruleset.ID]; ok {
		d, basis = s.typical(level, ev.Style)
	}
	cycles := slices.Repeat([]time.Duration{d}, seedWeight)
	for _, m := range page.Measurements {
		if m.Event == ev.ID && m.Paired == paired && !m.NoCycle && !m.Changeover && m.Excluded == "" {
			cycles = append(cycles, m.Cycle)
		}
	}
	n := len(cycles) - seedWeight
	if n > 0 {
		basis = "this event"
	}
	return median(cycles), basis, n
}

func (page *Page) estimate(q domain.DB, ring domain.Ring, planned time.Time, inSetup bool, competitors map[string]domain.Competitor, pubs []publication, breaks []domain.Break, now time.Time) (*RingEstimate, error) {
	est := &RingEstimate{Ring: ring.ID, RingName: ring.Name, Breaks: breaks}
	order, err := domain.RunningOrder(q, ring.ID)
	if err != nil {
		return nil, err
	}
	cur, err := domain.GetCursor(q, ring.ID)
	if err != nil {
		return nil, err
	}
	// Published routines in each event so far, and how many were paired.
	pairedShare := map[string][2]int{}
	for _, m := range page.Measurements {
		if m.Ring != ring.ID {
			continue
		}
		c := pairedShare[m.Event]
		c[0]++
		if m.Paired {
			c[1]++
		}
		pairedShare[m.Event] = c
	}
	// What the ring's times count from (26.13): a planned start still to come
	// until the ring has begun, else now, but nothing in setup while no start
	// is planned and nothing judged.
	begun := cur.EntryID != ""
	judged := slices.ContainsFunc(order, func(o domain.OrderedEntry) bool { return o.State == domain.RoutinePublished })
	switch {
	case !begun && planned.After(now):
		est.From = &planned
	case begun || !planned.IsZero() || judged || !inSetup:
		est.From = &now
	default:
		breaks = nil // a time of day has no place in a length
	}
	t := now
	if est.From != nil {
		t = *est.From
	}
	begin := t
	i, onFloor, err := domain.StandsAt(q, order, cur)
	if err != nil {
		return nil, err
	}
	currentEvent := ""
	if onFloor {
		currentEvent = order[i].Event.ID
		// The floor finishes at the later of now and the last publication plus a cycle (26.1).
		if r, _ := domain.GetRoutine(q, cur.EntryID); r != nil && r.State != domain.RoutinePublished {
			ev := order[i].Event
			d, _, _ := page.expected(ev, experienceOf(ev, competitors[order[i].Entry.CompetitorID]), cur.PairID != "")
			if n := len(pubs); n > 0 {
				if last := pubs[n-1].stamp.Wall.Add(d); last.After(t) {
					t = last
				}
			}
			ff := t
			est.FloorFinish = &ff
		}
	}
	take := func(o domain.OrderedEntry, from, to time.Time, onFloor bool) {
		if est.From == nil {
			return // no clash is known without times
		}
		est.turns = append(est.turns, turn{entry: o.Entry.ID, competitor: o.Entry.CompetitorID, ring: ring.ID, ringName: ring.Name, event: o.Event.Name, from: from, to: to, onFloor: onFloor})
	}
	current, err := domain.CurrentEntries(q, ring.ID)
	if err != nil {
		return nil, err
	}
	for _, o := range order {
		if o.State != domain.RoutinePublished && slices.Contains(current, o.Entry.ID) {
			take(o, now, t, true)
		}
	}
	advance := func(d time.Duration) {
		for _, b := range breaks {
			if !b.From.Before(t) && b.From.Before(t.Add(d)) {
				d += b.For
			}
		}
		t = t.Add(d)
	}
	start := func() time.Time {
		if est.From == nil {
			return time.Time{}
		}
		return t
	}
	lastEvent := currentEvent
	for j := i + 1; j < len(order); j++ {
		o := order[j]
		if r, _ := domain.GetRoutine(q, o.Entry.ID); r != nil && r.State == domain.RoutinePublished {
			continue
		}
		if cur.PairID != "" {
			if p, _ := domain.GetPair(q, cur.PairID); p != nil && (p.EntryA == o.Entry.ID || p.EntryB == o.Entry.ID) {
				continue
			}
		}
		ev := o.Event
		exp := experienceOf(ev, competitors[o.Entry.CompetitorID])
		share := pairedShare[ev.ID]
		asPairs := ev.PairingAllowed && share[0] > 0 && share[1]*2 > share[0]
		if ev.ID != lastEvent {
			d, basis, n := page.expected(ev, exp, false)
			est.Events = append(est.Events, Estimate{Event: ev.ID, EventName: ev.Name, Start: start(), Basis: basis, Samples: n, Changeover: true, Length: d})
			est.Entries = append(est.Entries, Estimate{Entry: o.Entry.ID, Competitor: competitors[o.Entry.CompetitorID].Name, Event: ev.ID, EventName: ev.Name, Start: start(), Basis: basis, Samples: n, Changeover: true})
			take(o, t, t.Add(d), false)
			advance(d)
			lastEvent = ev.ID
			continue
		}
		d, basis, n := page.expected(ev, exp, asPairs)
		if k := len(est.Events) - 1; k >= 0 && est.Events[k].Event == ev.ID {
			est.Events[k].Length += d
		}
		est.Entries = append(est.Entries, Estimate{Entry: o.Entry.ID, Competitor: competitors[o.Entry.CompetitorID].Name, Event: ev.ID, EventName: ev.Name, Start: start(), Basis: basis, Samples: n, Paired: asPairs})
		take(o, t, t.Add(d), false)
		if asPairs {
			// The partner shares the pair's cycle.
			if j+1 < len(order) && order[j+1].Event.ID == ev.ID {
				j++
				p := order[j]
				est.Entries = append(est.Entries, Estimate{Entry: p.Entry.ID, Competitor: competitors[p.Entry.CompetitorID].Name, Event: ev.ID, EventName: ev.Name, Start: start(), Basis: basis, Samples: n, Paired: true})
				take(p, t, t.Add(d), false)
			}
		}
		advance(d)
	}
	est.Length = t.Sub(begin)
	if est.From != nil && (len(est.Entries) > 0 || est.FloorFinish != nil) {
		f := t
		est.Finish = &f
	}
	return est, nil
}

func experienceOf(ev domain.Event, c domain.Competitor) string {
	if e := ev.Labels[domain.CategoryExperience]; e != "" {
		return e
	}
	return c.Experience
}

// ---- CSV (26.10) ----

// WriteCSV writes the measurements per routine, or the summary.
func (page *Page) WriteCSV(w io.Writer, summary bool) error {
	cw := csv.NewWriter(w)
	secs := func(d time.Duration) string { return fmt.Sprintf("%.1f", d.Seconds()) }
	if summary {
		cw.Write([]string{"group", "key", "count", "mean_s", "median_s", "min_s", "max_s", "spread_s", "timed", "mean_duration_s", "mean_remainder_s"})
		for _, st := range page.Statistics {
			cw.Write([]string{st.Group, st.Key, fmt.Sprint(st.Count), secs(st.Mean), secs(st.Median), secs(st.Min), secs(st.Max), secs(st.Spread), fmt.Sprint(st.Timed), secs(st.MeanDuration), secs(st.MeanRemainder)})
		}
		cw.Write([]string{"excluded", "", fmt.Sprint(page.Excluded)})
	} else {
		cw.Write([]string{"published", "ring", "event", "competitor", "experience", "style", "ruleset", "paired", "changeover", "cycle_s", "duration_s", "remainder_s", "excluded"})
		for _, m := range page.Measurements {
			cycle := ""
			if !m.NoCycle {
				cycle = secs(m.Cycle)
			}
			dur, rem := "", ""
			if m.Duration != nil {
				dur, rem = secs(*m.Duration), secs(*m.Remainder)
			}
			cw.Write([]string{m.Published.Format(time.RFC3339), m.RingName, m.EventName, m.Competitor, m.Experience, m.Style, m.Ruleset,
				fmt.Sprint(m.Paired), fmt.Sprint(m.Changeover), cycle, dur, rem, m.Excluded})
		}
	}
	cw.Flush()
	return cw.Error()
}
