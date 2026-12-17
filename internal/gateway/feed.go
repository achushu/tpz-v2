package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tpz/internal/domain"
	"tpz/internal/feed"
	"tpz/internal/health"
	"tpz/internal/store"
)

// The public feed (Requirement 25, design §10.1): the public results view,
// revisioned by the log's last sequence number, served on its own listener
// only to holders of a relay key, rate-limited per key, answering
// "unchanged" when the relay already holds the current revision. Each fetch
// updates the relay's record for the operations view; a relay that stops
// fetching raises an alert (25.14).

// RelayStopped is how long after its last fetch a relay counts as stopped.
const RelayStopped = 15 * time.Second

// RelayStatus is a relay as the operations view shows it (25.14).
type RelayStatus struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Created   time.Time  `json:"created"`
	Revoked   *time.Time `json:"revoked,omitempty"`
	LastFetch *time.Time `json:"last_fetch,omitempty"`
	Revision  int64      `json:"revision"`
	Behind    int64      `json:"behind"`
	Stopped   bool       `json:"stopped,omitempty"`
}

// FeedHandler is the feed listener's handler (25.6).
func (g *Server) FeedHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /feed", g.serveFeed)
	return mux
}

func (g *Server) limiter() *feed.Limiter {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.feedLimiter == nil {
		g.feedLimiter = feed.NewLimiter(1, 5)
	}
	return g.feedLimiter
}

// revision is the feed's current revision: the log's last sequence number,
// which changes with every accepted command (25.7). It is read in the
// transaction that builds what it numbers. A view's build is stamped with it
// too.
func revision(tx *sql.Tx) (seq int64, err error) {
	err = tx.QueryRow("SELECT coalesce(max(seq), 0) FROM log").Scan(&seq)
	return seq, err
}

func (g *Server) serveFeed(w http.ResponseWriter, r *http.Request) {
	plain := bearer(r)
	if plain == "" {
		plain = r.URL.Query().Get("key")
	}
	if plain == "" {
		writeError(w, http.StatusUnauthorized, "a relay key is required")
		return
	}
	key, _ := asideValue(r.Context(), g.store, func(tx *sql.Tx) (*feed.Key, error) {
		return feed.Lookup(tx, plain)
	})
	if key == nil || key.Revoked != nil {
		writeError(w, http.StatusUnauthorized, "the relay key is not valid")
		return
	}
	if !g.limiter().Allow(key.ID, time.Now()) {
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "too many requests; a relay fetches at most once a second")
		return
	}
	var on bool
	var view *domain.ResultsView
	var rev int64
	err := g.store.View(r.Context(), store.Requests, func(tx *sql.Tx) error {
		comp, err := domain.GetCompetition(tx)
		if err != nil {
			return err
		}
		if comp == nil || !domain.PublicOptionsOf(comp.Settings).Feed {
			return nil
		}
		on = true
		if rev, err = revision(tx); err != nil {
			return err
		}
		if have, _ := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64); have == rev {
			return nil
		}
		view, err = g.model.BuildResultsView(tx, domain.ResultsOptions{Public: true})
		return err
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the feed could not be built")
		return
	}
	now := time.Now()
	g.store.Aside(r.Context(), func(tx *sql.Tx) error { return feed.RecordFetch(tx, key.ID, now, rev) })
	g.noteFetch(key.ID, now)
	if !on {
		writeError(w, http.StatusNotFound, "the public feed is off")
		return
	}
	w.Header().Set("X-Feed-Revision", strconv.FormatInt(rev, 10))
	w.Header().Set("Cache-Control", "no-store")
	if view == nil {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	view.Format, view.FormatVersion, view.Revision = domain.FeedFormat, domain.FeedFormatVersion, rev
	generated := now.UTC()
	view.Generated = &generated
	writeJSON(w, http.StatusOK, view)
}

// noteFetch remembers a fetch for the stopped-fetching check.
func (g *Server) noteFetch(id string, at time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fetches == nil {
		g.fetches = map[string]time.Time{}
	}
	g.fetches[id] = at
}

// Relays lists the relay keys with their fetch records (25.14).
func (g *Server) Relays(tx *sql.Tx) ([]RelayStatus, error) {
	keys, err := feed.List(tx)
	if err != nil {
		return nil, err
	}
	rev, err := revision(tx)
	if err != nil {
		return nil, err
	}
	on, paused := g.feedState(tx)
	now := time.Now()
	out := make([]RelayStatus, 0, len(keys))
	for _, k := range keys {
		rs := RelayStatus{ID: k.ID, Name: k.Name, Created: k.Created, Revoked: k.Revoked, LastFetch: k.LastFetch, Revision: k.LastRevision}
		if k.LastFetch != nil {
			rs.Behind = rev - k.LastRevision
			if rs.Behind < 0 {
				rs.Behind = 0
			}
			rs.Stopped = on && !paused && k.Revoked == nil && now.Sub(*k.LastFetch) > RelayStopped
		}
		out = append(out, rs)
	}
	return out, nil
}

func (g *Server) feedState(tx *sql.Tx) (on, paused bool) {
	comp, _ := domain.GetCompetition(tx)
	if comp == nil {
		return false, false
	}
	return domain.PublicOptionsOf(comp.Settings).Feed, comp.Status == domain.StatusPaused
}

// checkRelays raises an alert for a relay that stopped fetching while the
// feed is on and the competition is not paused, and clears it when the
// relay returns (25.14, 19.10).
func (g *Server) checkRelays() {
	if g.monitor == nil {
		return
	}
	relays, _ := readValue(context.Background(), g.store, func(tx *sql.Tx) ([]RelayStatus, error) {
		return g.Relays(tx)
	})
	for _, r := range relays {
		device := "relay:" + r.ID
		switch {
		case r.Stopped && !g.monitor.Open(device, "relay"):
			g.monitor.Raise(health.Alert{Device: device, Kind: "relay", Message: fmt.Sprintf("relay %q stopped fetching the feed (last fetch %s ago)", r.Name, time.Since(*r.LastFetch).Round(time.Second)),
				Remedy: "check the relay host's link to the judging network and that the relay program is running"})
		case !r.Stopped && g.monitor.Open(device, "relay"):
			g.monitor.Clear(device, "relay")
		}
	}
}

// ---- organizer endpoints for keys (25.5) ----

func (g *Server) serveFeedKeys(w http.ResponseWriter, r *http.Request) {
	relays, err := readValue(r.Context(), g.store, func(tx *sql.Tx) ([]RelayStatus, error) {
		return g.Relays(tx)
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list relay keys")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": relays})
}

func (g *Server) serveFeedKeyIssue(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !readBody(w, r, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "a relay key needs a name")
		return
	}
	id := g.model.NewID()
	plain, err := asideValue(r.Context(), g.store, func(tx *sql.Tx) (string, error) {
		return feed.Issue(tx, id, body.Name, time.Now())
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not issue the key")
		return
	}
	g.Logf("relay key %q issued by %v", body.Name, r.Context().Value(userKey{}))
	g.refreshOrganizers()
	g.settleOffice()
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "name": body.Name, "key": plain})
}

func (g *Server) serveFeedKeyRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := g.store.Aside(r.Context(), func(tx *sql.Tx) error { return feed.Revoke(tx, id, time.Now()) })
	if errors.Is(err, feed.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such relay key, or already revoked")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not revoke the key")
		return
	}
	if g.monitor != nil {
		g.monitor.Clear("relay:"+id, "relay")
	}
	g.refreshOrganizers()
	g.settleOffice()
	writeJSON(w, http.StatusOK, map[string]string{"revoked": id})
}

var _ = json.Marshal
