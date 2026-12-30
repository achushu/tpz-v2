package gateway

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"tpz/internal/auth"
	"tpz/internal/backup"
	"tpz/internal/compfile"
	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/importer"
	"tpz/internal/store"
	"tpz/internal/timing"
)

// The organizer application's HTTP endpoints (Phase 6). Every one needs a
// signed-in session (21.1): the token from /api/login as a bearer token.
// Commands still travel over the WebSocket; these endpoints serve the
// previews, reports, exports and monitor settings that are not commands.

// Checks are the server's own readiness checks (19.11), set by the program.
func (g *Server) organizerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/import/preview", g.auth(g.serveImportPreview))
	mux.HandleFunc("POST /api/import/apply", g.auth(g.serveImportApply))
	mux.HandleFunc("POST /api/check", g.auth(g.serveCheck))
	mux.HandleFunc("GET /api/export/competition-file", g.auth(g.serveExportFile))
	mux.HandleFunc("GET /api/export/log", g.auth(g.serveExportLog))
	mux.HandleFunc("GET /api/backup", g.auth(g.serveBackupStatus))
	mux.HandleFunc("POST /api/backup", g.auth(g.serveBackupNow))
	mux.HandleFunc("GET /api/addresses", g.auth(g.serveAddresses))
	mux.HandleFunc("POST /api/address", g.auth(g.serveChooseAddress))
	mux.HandleFunc("GET /api/folders", g.auth(g.serveFolders))
	mux.HandleFunc("GET /api/rulesets", g.auth(g.serveRulesets))
	mux.HandleFunc("POST /api/rulesets", g.auth(g.serveRulesetAdd))
	mux.HandleFunc("GET /api/ops/readiness", g.auth(g.serveReadiness))
	mux.HandleFunc("GET /api/ops/thresholds", g.auth(g.serveThresholds))
	mux.HandleFunc("PUT /api/ops/thresholds", g.auth(g.serveSetThresholds))
	mux.HandleFunc("POST /api/ops/alerts/{id}/dismiss", g.auth(g.serveDismissAlert))
	mux.HandleFunc("GET /api/ops/history/{device}", g.auth(g.serveHistory))
	mux.HandleFunc("POST /api/ops/ready/{ring}", g.auth(g.serveReadyRequest))
	mux.HandleFunc("GET /api/audit", g.auth(g.serveAudit))
	mux.HandleFunc("GET /api/audit/result/{entry}/{seq}", g.auth(g.serveResultReplay))
	mux.HandleFunc("GET /api/timing", g.auth(g.serveTiming))
	mux.HandleFunc("GET /api/timing.csv", g.auth(g.serveTimingCSV))
	// Results (15.5–15.7, 24.8) and the feed's keys (25.5).
	mux.HandleFunc("GET /api/results", g.authOrPublic(false, g.serveResultsJSON))
	mux.HandleFunc("GET /api/results.csv", g.authOrPublic(false, g.serveResultsCSV))
	mux.HandleFunc("GET /api/all-around.csv", g.authOrPublic(false, g.serveAllAroundCSV))
	mux.HandleFunc("GET /api/results/routine/{entry}", g.authOrPublic(true, g.serveRoutineDetail))
	// The organizer's alone, whatever the public settings (15.8).
	mux.HandleFunc("GET /api/results/deductions", g.auth(g.serveResultDeductions))
	mux.HandleFunc("GET /api/feed/keys", g.auth(g.serveFeedKeys))
	mux.HandleFunc("POST /api/feed/keys", g.auth(g.serveFeedKeyIssue))
	mux.HandleFunc("POST /api/feed/keys/{id}/revoke", g.auth(g.serveFeedKeyRevoke))
	g.updateRoutes(mux)
	mux.HandleFunc("GET /api/session", g.auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"user": r.Context().Value(userKey{})})
	}))
}

type userKey struct{}

// bearer is the token a request carries in its Authorization header: an
// organizer's session, or a relay's key. "" when it carries none.
func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// session returns the organizer's session a request is signed in with.
func (g *Server) session(r *http.Request) (*auth.Session, error) {
	token := bearer(r)
	return asideValue(r.Context(), g.store, func(tx *sql.Tx) (*auth.Session, error) {
		return auth.Authenticate(tx, token, time.Now())
	})
}

// auth wraps a handler so that only a signed-in organizer reaches it.
func (g *Server) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, err := g.session(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "sign in first")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), userKey{}, sess.User)))
	}
}

func (g *Server) organizerRequest(r *http.Request, id string) domain.Request {
	user, _ := r.Context().Value(userKey{}).(string)
	return domain.Request{ID: id, Actor: store.Actor{Kind: store.ActorUser, ID: user}}
}

// smallBody is the limit on a request that carries a name and passwords:
// sign-in is open to every device on the network.
const smallBody = 4096

// readBody reads the body of a request from the organizer's pages.
func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	return readBodyUpTo(w, r, v, 32<<20, "the request body is not what this endpoint expects")
}

// readBodyUpTo reads a body of at most limit bytes into v, or answers the
// request with what was expected.
func readBodyUpTo(w http.ResponseWriter, r *http.Request, v any, limit int64, expected string) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, expected)
		return false
	}
	return true
}

// ---- import (2.3–2.6, 2.8, 2.14) ----

type importRequest struct {
	// Source is the competition file's text; ID an identifier for the
	// apply, so that a retried confirmation applies once.
	Source  string           `json:"source"`
	ID      string           `json:"id,omitempty"`
	Options importer.Options `json:"options"`
}

func (g *Server) serveImportPreview(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if !readBody(w, r, &req) {
		return
	}
	preview, err := requestValue(r.Context(), g.store, func(tx *sql.Tx) (*importer.Preview, error) {
		return importer.Plan(tx, g.model.Rulesets(), []byte(req.Source), req.Options)
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preview": preview, "can_apply": preview.CanApply(req.Options)})
}

func (g *Server) serveImportApply(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if !readBody(w, r, &req) {
		return
	}
	if req.ID == "" {
		req.ID = fmt.Sprintf("import/%d", time.Now().UnixNano())
	}
	preview, _, err := importer.Apply(r.Context(), g.store, g.model, g.organizerRequest(r, req.ID), []byte(req.Source), req.Options)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": userMessage(err), "preview": preview})
		return
	}
	g.settleOffice()
	writeJSON(w, http.StatusOK, map[string]any{"preview": preview})
}

// serveCheck validates a file against the open competition without
// importing it (2.14): the problems with record, field and reason (2.5), a
// cause that several records share stated once.
func (g *Server) serveCheck(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if !readBody(w, r, &req) {
		return
	}
	var problems compfile.Problems
	g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
		_, problems = compfile.Check([]byte(req.Source), &compfile.StoreContext{Q: tx, Rulesets: g.model.Rulesets()})
		return nil
	})
	type problem struct {
		Record, Key, Path, Message string
		Line, Column               int
	}
	out := make([]problem, 0, len(problems))
	for _, p := range problems.Summary() {
		out = append(out, problem{Record: p.Record, Key: p.Key, Path: p.Path, Message: p.Message, Line: p.Line, Column: p.Column})
	}
	writeJSON(w, http.StatusOK, map[string]any{"problems": out})
}

// ---- exports (2.12, 17.5) ----

func (g *Server) serveExportFile(w http.ResponseWriter, r *http.Request) {
	var out []byte
	err := g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
		f, err := importer.Export(tx, "exported from Ten Point Zero "+g.Version+" on "+time.Now().Format("2006-01-02"))
		if err != nil {
			return err
		}
		out, err = compfile.Write(f)
		return err
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, userMessage(err))
		return
	}
	w.Header().Set("Content-Type", "application/yaml")
	w.Header().Set("Content-Disposition", `attachment; filename="competition.yaml"`)
	w.Write(out)
}

func (g *Server) serveExportLog(w http.ResponseWriter, r *http.Request) {
	info := g.exportInfo()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": backup.FileName(info.Competition, time.Now())}))
	m, err := g.store.Export(r.Context(), w, info)
	switch {
	case err != nil:
		g.Logf("export: %v", err)
	case len(m.DevicesLeftOut) > 0:
		g.Logf("export: left out of the devices folder: %s", strings.Join(m.DevicesLeftOut, "; "))
	}
}

// ---- rulesets (3.3, 3.5) ----

func (g *Server) serveRulesets(w http.ResponseWriter, r *http.Request) {
	var out []domain.ManageRuleset
	g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
		out = g.model.ManageRulesets(tx)
		return nil
	})
	writeJSON(w, http.StatusOK, map[string]any{"rulesets": out})
}

// serveRulesetAdd adds a definition: the source is validated in full and
// each problem reported with its location (3.3, 3.4).
func (g *Server) serveRulesetAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source string `json:"source"`
	}
	if !readBody(w, r, &req) {
		return
	}
	cmd := &domain.RulesetAdd{Source: req.Source}
	if _, err := g.model.Do(r.Context(), g.store, g.organizerRequest(r, fmt.Sprintf("ruleset.add/%d", time.Now().UnixNano())), cmd); err != nil {
		if rej, ok := domain.IsRejection(err); ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": rej.Message, "code": rej.Code})
			return
		}
		writeError(w, http.StatusBadRequest, userMessage(err))
		return
	}
	g.settleOffice()
	writeJSON(w, http.StatusOK, map[string]any{"ref": cmd.Ref})
}

// ---- operations (19.3, 19.5, 19.8, 19.11, 19.13) ----

func (g *Server) serveReadiness(w http.ResponseWriter, r *http.Request) {
	if g.monitor == nil {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}
	// The server's checks touch folders, and are asked with no read of the
	// store open: a backup drive that does not answer would hold one of the
	// two connections that requests have, and the journal with it.
	server := health.ServerItems(g.Checks)
	rep, err := requestValue(r.Context(), g.store, func(tx *sql.Tx) (*health.Report, error) {
		return g.monitor.Readiness(tx, g.model, server, g.IsConnected)
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, userMessage(err))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (g *Server) serveThresholds(w http.ResponseWriter, r *http.Request) {
	if g.monitor == nil {
		writeJSON(w, http.StatusOK, health.DefaultThresholds())
		return
	}
	writeJSON(w, http.StatusOK, g.monitor.Thresholds())
}

// serveSetThresholds changes the thresholds it is sent and leaves the others,
// so that two organizers do not undo each other's (20.19).
func (g *Server) serveSetThresholds(w http.ResponseWriter, r *http.Request) {
	t := health.DefaultThresholds()
	if g.monitor != nil {
		t = g.monitor.Thresholds()
	}
	if !readBody(w, r, &t) {
		return
	}
	if t.HeartbeatInterval <= 0 || t.MissedFailing <= 0 || t.Window <= 0 {
		writeError(w, http.StatusBadRequest, "the heartbeat interval, the missed-heartbeat limit and the window must be positive")
		return
	}
	if g.monitor != nil {
		g.monitor.SetThresholds(t)
	}
	if g.OnThresholds != nil {
		g.OnThresholds(t)
	}
	writeJSON(w, http.StatusOK, t)
}

func (g *Server) serveDismissAlert(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || g.monitor == nil || !g.monitor.Dismiss(id) {
		writeError(w, http.StatusNotFound, "no such alert")
		return
	}
	g.refreshOrganizers()
	g.settleOffice()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (g *Server) serveHistory(w http.ResponseWriter, r *http.Request) {
	since := time.Now().Add(-24 * time.Hour)
	if s := r.URL.Query().Get("since"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			since = t
		}
	}
	var samples []health.Sample
	if g.monitor != nil {
		var err error
		if samples, err = g.monitor.History(r.PathValue("device"), since); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read the history")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": r.PathValue("device"), "since": since, "samples": samples})
}

func (g *Server) serveReadyRequest(w http.ResponseWriter, r *http.Request) {
	if err := g.ReadyRequest(r.Context(), r.PathValue("ring")); err != nil {
		writeError(w, http.StatusBadRequest, userMessage(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- audit trail (18.1–18.3) ----

// AuditEntry is one log entry as the organizer views it.
type AuditEntry struct {
	Seq     int64           `json:"seq"`
	Wall    time.Time       `json:"wall"`
	Actor   store.Actor     `json:"actor"`
	Device  string          `json:"device,omitempty"`
	Kind    string          `json:"kind"`
	Target  string          `json:"target,omitempty"`
	Payload json.RawMessage `json:"payload"`
}

// auditFilter says which entries concern a routine, event, ring or seat
// (18.2): by the command's target, the ids its payload names and the seats it
// brought a device to. A ring's trail covers its routines and its seats as well
// as the ring itself, and an event's the entries added to it, those removed
// since (13.9) included.
type auditFilter struct {
	entries map[string]bool
	rings   map[string]bool
	seats   map[string]bool
}

func (f auditFilter) matches(e store.Entry) bool {
	if f.entries == nil && f.rings == nil && f.seats == nil {
		return true
	}
	var p struct {
		Entry string `json:"entry"`
		ID    string `json:"id"`
		Event string `json:"event"`
		Ring  string `json:"ring"`
		Seat  string `json:"seat"`
		Both  *struct{ Entry string }
		// The routines a start of a pair's timer started (23.6).
		Entries []string `json:"entries"`
		To      string   `json:"to"`
		Move    *struct {
			To string `json:"to"`
		} `json:"move"`
	}
	json.Unmarshal(e.Payload, &p)
	if f.entries != nil {
		if f.entries[e.Target] || f.entries[p.Entry] || f.entries[p.ID] || f.entries[p.Event] || f.entries[p.To] || (p.Both != nil && f.entries[p.Both.Entry]) || (p.Move != nil && f.entries[p.Move.To]) ||
			slices.ContainsFunc(p.Entries, func(id string) bool { return f.entries[id] }) {
			return true
		}
	}
	if f.rings != nil && (f.rings[e.Target] || f.rings[p.Ring]) {
		return true
	}
	if f.seats != nil && ((e.Actor.Kind == store.ActorSeat && f.seats[e.Actor.ID]) || f.seats[p.Seat] || f.seats[e.Target] ||
		slices.ContainsFunc(domain.SeatsTaken(e), func(s domain.SeatTaken) bool { return f.seats[s.Seat] })) {
		return true
	}
	return false
}

func (g *Server) serveAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := auditFilter{}
	if seat := q.Get("seat"); seat != "" {
		f.seats = map[string]bool{seat: true}
	}
	if routine := q.Get("routine"); routine != "" {
		f.entries = map[string]bool{routine: true}
	}
	if event := q.Get("event"); event != "" {
		f.entries = map[string]bool{event: true}
		g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
			entries, _ := domain.ListEntries(tx, event)
			for _, e := range entries {
				f.entries[e.ID] = true
			}
			return nil
		})
	}
	if ring := q.Get("ring"); ring != "" {
		f.rings = map[string]bool{ring: true}
		f.seats = map[string]bool{}
		f.entries = map[string]bool{}
		g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
			seats, _ := domain.ListSeats(tx, ring)
			for _, s := range seats {
				f.seats[s.ID] = true
			}
			events, _ := domain.ListEvents(tx, ring)
			for _, ev := range events {
				f.entries[ev.ID] = true
				entries, _ := domain.ListEntries(tx, ev.ID)
				for _, e := range entries {
					f.entries[e.ID] = true
				}
			}
			return nil
		})
	}
	all, err := g.store.Entries(r.Context(), 0, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot read the log")
		return
	}
	var out []AuditEntry
	for _, e := range all {
		if f.matches(e) {
			out = append(out, AuditEntry{Seq: e.Seq, Wall: e.Stamp.Wall, Actor: e.Actor, Device: e.Device, Kind: e.Kind, Target: e.Target, Payload: e.Payload})
		}
	}
	if q.Get("format") == "csv" {
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="audit.csv"`)
		cw := csvWriter{csv.NewWriter(w)}
		cw.Write([]string{"seq", "time", "actor_kind", "actor", "device", "kind", "target", "payload"})
		for _, e := range out {
			cw.Write([]string{strconv.FormatInt(e.Seq, 10), e.Wall.Format(time.RFC3339Nano), e.Actor.Kind, e.Actor.ID, e.Device, e.Kind, e.Target, string(e.Payload)})
		}
		cw.Flush()
		return
	}
	if out == nil {
		out = []AuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": out})
}

// serveResultReplay shows how a published result was calculated from the
// inputs as they stood at publication (18.3): the record's explanation and
// components, and every input command for the routine logged before it.
func (g *Server) serveResultReplay(w http.ResponseWriter, r *http.Request) {
	entry := r.PathValue("entry")
	seq, _ := strconv.Atoi(r.PathValue("seq"))
	var rec *domain.ResultRecord
	g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
		rs, _ := domain.ListResults(tx, entry)
		for i := range rs {
			if rs[i].Seq == seq {
				rec = &rs[i]
			}
		}
		return nil
	})
	if rec == nil {
		writeError(w, http.StatusNotFound, "no such result")
		return
	}
	all, err := g.store.Entries(r.Context(), 0, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot read the log")
		return
	}
	f := auditFilter{entries: map[string]bool{entry: true}}
	var inputs []AuditEntry
	var publishSeq int64
	for _, e := range all {
		if e.Kind == domain.KindCompetitionReset {
			inputs = nil // inputs a reset discarded are not this result's (13.10)
			continue
		}
		if !f.matches(e) {
			continue
		}
		if e.Kind == "publish" && strings.Contains(string(e.Payload), fmt.Sprintf(`"id":%q`, rec.ID)) {
			publishSeq = e.Seq
			break
		}
		if strings.HasPrefix(e.Kind, "score.") || strings.HasPrefix(e.Kind, "mark") || strings.HasPrefix(e.Kind, "checklist.") || strings.HasPrefix(e.Kind, "adjustment.") || strings.HasPrefix(e.Kind, "panel.") || strings.HasPrefix(e.Kind, "timer.") || e.Kind == "reopen" {
			inputs = append(inputs, AuditEntry{Seq: e.Seq, Wall: e.Stamp.Wall, Actor: e.Actor, Device: e.Device, Kind: e.Kind, Target: e.Target, Payload: e.Payload})
		}
	}
	if inputs == nil {
		inputs = []AuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": rec, "published_seq": publishSeq, "inputs": inputs})
}

// ---- timing (Requirement 26) ----

func (g *Server) timingPage(ctx context.Context) (*timing.Page, error) {
	return timing.Build(ctx, g.store, time.Now())
}

func (g *Server) serveTiming(w http.ResponseWriter, r *http.Request) {
	page, err := g.timingPage(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, userMessage(err))
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (g *Server) serveTimingCSV(w http.ResponseWriter, r *http.Request) {
	page, err := g.timingPage(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, userMessage(err))
		return
	}
	summary := r.URL.Query().Get("per") == "summary"
	w.Header().Set("Content-Type", "text/csv")
	name := "timing-routines.csv"
	if summary {
		name = "timing-summary.csv"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name))
	page.WriteCSV(w, summary)
}
