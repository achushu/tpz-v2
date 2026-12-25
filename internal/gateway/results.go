package gateway

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// Results exports (15.5, 15.6, 24.8) and the per-routine detail the results
// application shows (11.9). Each is the organizer's, and anyone's on the
// network when the organizer makes results public (15.7); judges' inputs
// are public only when the organizer enables showing them (25.3).

// authOrPublic admits a signed-in organizer, or anyone when results are
// public; inputs additionally needs the show-inputs setting for the public.
func (g *Server) authOrPublic(inputs bool, h func(w http.ResponseWriter, r *http.Request, organizer bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if bearer(r) != "" {
			if sess, _ := g.session(r); sess != nil {
				h(w, r, true)
				return
			}
		}
		var pub domain.PublicOptions
		g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
			if comp, _ := domain.GetCompetition(tx); comp != nil {
				pub = domain.PublicOptionsOf(comp.Settings)
			}
			return nil
		})
		if !pub.Results {
			writeError(w, http.StatusForbidden, "results are not public")
			return
		}
		if inputs && !pub.ShowInputs {
			writeError(w, http.StatusForbidden, "judges' inputs are not public")
			return
		}
		h(w, r, false)
	}
}

func csvResponse(w http.ResponseWriter, name string) csvWriter {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Write([]byte{0xEF, 0xBB, 0xBF}) // a byte order mark, so that spreadsheets read UTF-8 names
	return csvWriter{csv.NewWriter(w)}
}

// csvWriter writes every cell as text (21.2): a name or reason that begins
// like a spreadsheet formula is prefixed with an apostrophe, so that no
// entered text runs when the export is opened. Numbers are left alone.
type csvWriter struct{ *csv.Writer }

func (w csvWriter) Write(row []string) error {
	out := make([]string, len(row))
	for i, c := range row {
		out[i] = csvSafe(c)
	}
	return w.Writer.Write(out)
}

func csvSafe(cell string) string {
	if cell == "" {
		return cell
	}
	switch cell[0] {
	case '=', '@', '\t', '\r':
		return "'" + cell
	case '+', '-':
		if _, err := strconv.ParseFloat(cell, 64); err == nil {
			return cell
		}
		return "'" + cell
	}
	return cell
}

// serveResultsCSV exports standings per event or for the whole competition
// (15.5); detail=1 adds each routine's inputs, components, adjustments,
// duration and ruleset version (15.6).
func (g *Server) serveResultsCSV(w http.ResponseWriter, r *http.Request, organizer bool) {
	eventID := r.URL.Query().Get("event")
	detail := r.URL.Query().Get("detail") == "1"
	var view *domain.ResultsView
	details := map[string]*routineDetail{}
	err := g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
		var err error
		view, err = g.model.BuildResultsView(tx, domain.ResultsOptions{Organizer: organizer, Public: true})
		if err != nil || !detail {
			return err
		}
		for _, es := range view.Events {
			if eventID != "" && es.Event.ID != eventID {
				continue
			}
			for _, s := range es.Ranked {
				d, err := g.routineDetail(tx, s.Entry)
				if err != nil {
					return err
				}
				details[s.Entry] = d
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not build the results")
		return
	}
	if detail && !organizer && !view.Inputs {
		writeError(w, http.StatusForbidden, "judges' inputs are not public")
		return
	}
	name := "results.csv"
	if eventID != "" {
		name = "results-" + eventID + ".csv"
	}
	cw := csvResponse(w, name)
	head := []string{"ring", "event", "rank", "tie", "competitor", "bib", "team", "result", "status", "components", "published", "ruleset"}
	if detail {
		head = append(head, "duration_s", "inputs", "adjustments")
	}
	cw.Write(head)
	for _, es := range view.Events {
		if eventID != "" && es.Event.ID != eventID {
			continue
		}
		for _, s := range es.Ranked {
			tie := ""
			if s.Tied {
				tie = "tied"
			} else if s.Manual {
				tie = "resolved manually"
			}
			row := []string{es.RingName, es.Event.Name, strconv.Itoa(s.Rank), tie, s.Competitor.Name, s.Competitor.Bib, s.Competitor.Team, s.Value, s.Status,
				components(s.Components), s.Published.Local().Format("2006-01-02 15:04:05"), s.Ruleset.String()}
			if detail {
				d := details[s.Entry]
				dur := ""
				if s.Duration != nil {
					dur = strconv.FormatFloat(float64(*s.Duration)/1000, 'f', 1, 64)
				}
				row = append(row, dur, d.inputsText(), d.adjustmentsText())
			}
			cw.Write(row)
		}
		for _, u := range es.Unranked {
			row := []string{es.RingName, es.Event.Name, "", "unranked", u.Competitor.Name, u.Competitor.Bib, u.Competitor.Team, "", "no result", "", "", ""}
			if detail {
				row = append(row, "", "", "")
			}
			cw.Write(row)
		}
	}
	cw.Flush()
}

func components(c map[string]string) string {
	keys := slices.Sorted(maps.Keys(c))
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+c[k])
	}
	return strings.Join(parts, "; ")
}

// serveAllAroundCSV exports the all-around standings (24.8).
func (g *Server) serveAllAroundCSV(w http.ResponseWriter, r *http.Request, organizer bool) {
	view, err := requestValue(r.Context(), g.store, func(tx *sql.Tx) (*domain.ResultsView, error) {
		return g.model.BuildResultsView(tx, domain.ResultsOptions{Organizer: organizer, Public: true})
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not build the standings")
		return
	}
	cw := csvResponse(w, "all-around.csv")
	cw.Write([]string{"group", "rank", "tie", "competitor", "bib", "team", "total", "scores_counted", "scores", "qualified"})
	if view.AllAround == nil {
		cw.Flush()
		return
	}
	write := func(group string, s domain.AllAroundStanding) {
		var scores []string
		for _, sc := range s.Scores {
			mark := ""
			if sc.Counted {
				mark = "*"
			}
			scores = append(scores, fmt.Sprintf("%s%s=%s (%d.)", mark, sc.EventName, sc.Value, sc.Placing))
		}
		tie := ""
		if s.Tied {
			tie = "tied"
		} else if s.Manual {
			tie = "resolved manually"
		}
		rank := ""
		if s.Rank > 0 {
			rank = strconv.Itoa(s.Rank)
		}
		cw.Write([]string{group, rank, tie, s.Competitor.Name, s.Competitor.Bib, s.Competitor.Team, s.Total, strconv.Itoa(s.Count), strings.Join(scores, "; "), strconv.FormatBool(s.Qualified)})
	}
	for _, grp := range view.AllAround.Groups {
		for _, s := range grp.Ranked {
			write(grp.Key, s)
		}
		for _, s := range grp.NotQualified {
			write(grp.Key, s)
		}
	}
	cw.Flush()
}

// routineDetail is what the results application shows for one routine
// (15.6, 11.9): every input by position with on-behalf marks, the
// adjustments with reasons, the duration, the ruleset version and the
// result history.
type routineDetail struct {
	Entry       string                `json:"entry"`
	Inputs      []inputLine           `json:"inputs"`
	Adjustments []domain.Adjustment   `json:"adjustments"`
	Duration    *int64                `json:"duration_ms,omitempty"`
	Results     []domain.ResultRecord `json:"results"`
}

type inputLine struct {
	Panel     string `json:"panel"`
	Position  string `json:"position"`
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	JudgeName string `json:"judge_name,omitempty"`
	OnBehalf  string `json:"on_behalf,omitempty"`
}

func (g *Server) routineDetail(tx *sql.Tx, entryID string) (*routineDetail, error) {
	in, err := domain.GetInputs(tx, entryID)
	if err != nil {
		return nil, err
	}
	d := &routineDetail{Entry: entryID, Inputs: []inputLine{}, Adjustments: []domain.Adjustment{}}
	for _, s := range in.Scores {
		d.Inputs = append(d.Inputs, inputLine{Panel: s.Panel, Position: s.Position, Kind: "score", Value: s.Value, JudgeName: s.JudgeName, OnBehalf: s.OnBehalf})
	}
	byPos := map[string][]string{}
	var posOrder []string
	for _, m := range in.Marks {
		k := m.Panel + "/" + m.Position
		if _, ok := byPos[k]; !ok {
			posOrder = append(posOrder, k)
		}
		code := m.Code
		if code == "" {
			code = "?"
		}
		byPos[k] = append(byPos[k], code)
	}
	for _, k := range posOrder {
		panel, pos, _ := strings.Cut(k, "/")
		d.Inputs = append(d.Inputs, inputLine{Panel: panel, Position: pos, Kind: "marks", Value: strings.Join(byPos[k], " ")})
	}
	// The checklist that counts for each position: the one its judge locked, or
	// the marks as they are (9.2).
	if len(in.Checklists)+len(in.ChecklistDrafts) > 0 {
		calc, err := g.model.Calculate(tx, entryID)
		if err != nil {
			return nil, err
		}
		line := func(panel, position, judge string, elements int) {
			confirmed, _ := calc.ChecklistMarks(panel, position)
			d.Inputs = append(d.Inputs, inputLine{Panel: panel, Position: position, Kind: "checklist", Value: fmt.Sprintf("%d of %d confirmed", confirmed, elements), JudgeName: judge})
		}
		for _, c := range in.Checklists {
			if !c.Reopened {
				line(c.Panel, c.Position, c.JudgeName, len(c.Outcomes))
			}
		}
		for _, c := range in.ChecklistDrafts {
			line(c.Panel, c.Position, c.JudgeName, len(c.Outcomes))
		}
	}
	for _, a := range in.Adjustments {
		if !a.Removed {
			d.Adjustments = append(d.Adjustments, a)
		}
	}
	if t, _ := domain.GetTimer(tx, entryID); t != nil {
		if dur, ok, _ := t.Duration(); ok {
			ms := dur.Milliseconds()
			d.Duration = &ms
		}
	}
	d.Results, err = domain.ListResults(tx, entryID)
	if d.Results == nil {
		d.Results = []domain.ResultRecord{}
	}
	return d, err
}

func (d *routineDetail) inputsText() string {
	var parts []string
	for _, in := range d.Inputs {
		s := in.Position + "=" + in.Value
		if in.OnBehalf != "" {
			s += " (on behalf, by " + in.OnBehalf + ")"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

func (d *routineDetail) adjustmentsText() string {
	var parts []string
	for _, a := range d.Adjustments {
		s := a.Value
		if a.Code != "" {
			s += " code " + a.Code
		}
		if a.Reason != "" {
			s += " " + a.Reason
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

func (g *Server) serveRoutineDetail(w http.ResponseWriter, r *http.Request, organizer bool) {
	var d *routineDetail
	err := g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
		entry, err := domain.GetEntry(tx, r.PathValue("entry"))
		if err != nil || entry == nil {
			return err
		}
		d, err = g.routineDetail(tx, entry.ID)
		return err
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the routine")
		return
	}
	if d == nil {
		writeError(w, http.StatusNotFound, "no such routine")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// serveResultDeductions lists, by entry, the deductions and adjustments that
// counted against each ranked entry's result, for the organizer's standings
// (15.8). It is a request and not part of the results view because it reads
// every input of the competition: the organizer's page asks when it shows the
// standings and again when they change. They follow from the log alone, so they
// are worked out once for however many pages ask.
func (g *Server) serveResultDeductions(w http.ResponseWriter, r *http.Request) {
	b, err := g.kept.deductions.get(r.Context(), g, store.Requests, func(tx *sql.Tx) (any, error) {
		entries, err := g.model.ResultDeductions(tx)
		return map[string]any{"entries": entries}, err
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the deductions")
		return
	}
	writeJSON(w, http.StatusOK, b.data)
}

// serveResultsJSON is the results view over HTTP, for the printable page
// and anything that does not keep a connection (15.5, 15.7).
func (g *Server) serveResultsJSON(w http.ResponseWriter, r *http.Request, organizer bool) {
	view, err := requestValue(r.Context(), g.store, func(tx *sql.Tx) (*domain.ResultsView, error) {
		return g.model.BuildResultsView(tx, domain.ResultsOptions{Organizer: organizer, Public: true})
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not build the results")
		return
	}
	writeJSON(w, http.StatusOK, view)
}
