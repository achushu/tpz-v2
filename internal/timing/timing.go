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
	"math"
	"sort"
	"strings"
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
type Estimate struct {
	Entry      string    `json:"entry,omitempty"`
	Competitor string    `json:"competitor,omitempty"`
	Event      string    `json:"event"`
	EventName  string    `json:"event_name"`
	Start      time.Time `json:"start"`
	Basis      string    `json:"basis"`
	Samples    int       `json:"samples"`
	Paired     bool      `json:"paired,omitempty"`
	Changeover bool      `json:"changeover,omitempty"`
}

// RingEstimate is a ring's timeline from now (26.1).
type RingEstimate struct {
	Ring        string         `json:"ring"`
	RingName    string         `json:"ring_name"`
	FloorFinish *time.Time     `json:"floor_finish,omitempty"`
	Entries     []Estimate     `json:"entries"`
	Events      []Estimate     `json:"events"`
	Finish      *time.Time     `json:"finish,omitempty"`
	Breaks      []domain.Break `json:"breaks,omitempty"`
}

// Page is the timing page (26.1, 26.5, 26.8, 26.9).
type Page struct {
	At           time.Time      `json:"at"`
	Measurements []Measurement  `json:"measurements"`
	Excluded     int            `json:"excluded"`
	Statistics   []Stats        `json:"statistics"`
	Estimates    []RingEstimate `json:"estimates"`
	DefaultCycle time.Duration  `json:"default_cycle"`
	Outlier      time.Duration  `json:"outlier"`
}

type publication struct {
	entry   string
	ring    string
	event   string
	seq     int64
	stamp   store.Stamp
	pair    map[string]bool // the entries of its pair, when paired
	timed   *time.Duration
	changeo bool
}

type interval struct{ from, to time.Time }

func (iv interval) overlaps(a, b time.Time) bool {
	if iv.to.IsZero() {
		return !b.Before(iv.from)
	}
	return a.Before(iv.to) && b.After(iv.from)
}

// Build computes the page from the log and the current state.
func Build(ctx context.Context, s *store.Store, m *domain.Model, now time.Time) (*Page, error) {
	entries, err := s.Entries(ctx, 0, 0)
	if err != nil {
		return nil, err
	}
	page := &Page{At: now, DefaultCycle: DefaultCycle, Outlier: DefaultOutlier}
	err = s.Read(ctx, func(tx *sql.Tx) error { return page.build(tx, m, entries, now) })
	return page, err
}

func (page *Page) build(q domain.DB, m *domain.Model, log []store.Entry, now time.Time) error {
	comp, err := domain.GetCompetition(q)
	if err != nil {
		return err
	}
	if comp != nil {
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
		est, err := page.estimate(q, r, events, competitors, byRing[r.ID], breaks[r.ID], now)
		if err != nil {
			return err
		}
		page.Estimates = append(page.Estimates, *est)
	}
	return nil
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

// ---- estimates (26.1, 26.4, 26.5, 26.7) ----

// expected picks the expected cycle for an entry by the fallback order in
// 26.4: same experience and style in the ring, then across rings, then the
// experience, then the style, then everything; the default before any.
func (page *Page) expected(ring, experience, style string, paired, changeover bool) (time.Duration, string, int) {
	type level struct {
		basis string
		match func(Measurement) bool
	}
	same := func(m Measurement) bool { return m.Paired == paired && m.Changeover == changeover }
	levels := []level{
		{"same level and style in this ring", func(m Measurement) bool {
			return same(m) && m.Ring == ring && m.Experience == experience && m.Style == style
		}},
		{"same level and style, all rings", func(m Measurement) bool { return same(m) && m.Experience == experience && m.Style == style }},
		{"same level", func(m Measurement) bool { return same(m) && m.Experience == experience }},
		{"same style", func(m Measurement) bool { return same(m) && m.Style == style }},
		{"whole competition", func(m Measurement) bool { return same(m) }},
	}
	if changeover {
		levels = []level{
			{"changeovers in this ring", func(m Measurement) bool { return m.Changeover && m.Ring == ring }},
			{"changeovers, all rings", func(m Measurement) bool { return m.Changeover }},
		}
	}
	for _, l := range levels {
		var ds []time.Duration
		for _, m := range page.Measurements {
			if !m.NoCycle && m.Excluded == "" && l.match(m) {
				ds = append(ds, m.Cycle)
			}
		}
		if len(ds) > 0 {
			return median(ds), l.basis, len(ds)
		}
	}
	if paired {
		// No paired samples yet: a pair is taken as one cycle (26.4).
		d, basis, n := page.expected(ring, experience, style, false, false)
		return d, basis + " (unpaired samples)", n
	}
	return page.DefaultCycle, "default cycle time", 0
}

func (page *Page) estimate(q domain.DB, ring domain.Ring, events map[string]domain.Event, competitors map[string]domain.Competitor, pubs []publication, breaks []domain.Break, now time.Time) (*RingEstimate, error) {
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
	t := now
	i := -1
	for j, o := range order {
		if o.Entry.ID == cur.EntryID {
			i = j
		}
	}
	currentEvent := ""
	if i >= 0 {
		currentEvent = order[i].Event.ID
		// The floor finishes at the later of now and the last publication plus a cycle (26.1).
		if r, _ := domain.GetRoutine(q, cur.EntryID); r != nil && r.State != domain.RoutinePublished {
			ev := order[i].Event
			d, _, _ := page.expected(ring.ID, experienceOf(ev, competitors[order[i].Entry.CompetitorID]), ev.Style, cur.PairID != "", false)
			t = now
			if n := len(pubs); n > 0 {
				if last := pubs[n-1].stamp.Wall.Add(d); last.After(t) {
					t = last
				}
			}
			ff := t
			est.FloorFinish = &ff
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
			// The first entry of an upcoming event takes the changeover (26.3, 26.4).
			d, basis, n := page.expected(ring.ID, exp, ev.Style, false, true)
			est.Events = append(est.Events, Estimate{Event: ev.ID, EventName: ev.Name, Start: t, Basis: basis, Samples: n, Changeover: true})
			est.Entries = append(est.Entries, Estimate{Entry: o.Entry.ID, Competitor: competitors[o.Entry.CompetitorID].Name, Event: ev.ID, EventName: ev.Name, Start: t, Basis: basis, Samples: n, Changeover: true})
			advance(d)
			lastEvent = ev.ID
			continue
		}
		d, basis, n := page.expected(ring.ID, exp, ev.Style, asPairs, false)
		est.Entries = append(est.Entries, Estimate{Entry: o.Entry.ID, Competitor: competitors[o.Entry.CompetitorID].Name, Event: ev.ID, EventName: ev.Name, Start: t, Basis: basis, Samples: n, Paired: asPairs})
		if asPairs {
			// The partner shares the pair's cycle.
			if j+1 < len(order) && order[j+1].Event.ID == ev.ID {
				j++
				p := order[j]
				est.Entries = append(est.Entries, Estimate{Entry: p.Entry.ID, Competitor: competitors[p.Entry.CompetitorID].Name, Event: ev.ID, EventName: ev.Name, Start: t, Basis: basis, Samples: n, Paired: true})
			}
		}
		advance(d)
	}
	if len(est.Entries) > 0 || est.FloorFinish != nil {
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

var _ = math.Abs
var _ = strings.TrimSpace
