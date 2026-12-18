package gateway

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"tpz/internal/domain"
	"tpz/internal/feed"
	"tpz/internal/health"
	"tpz/internal/httpgz"
	"tpz/internal/store"
)

// The public feed (Requirement 25, design §10.1): the public results view,
// revisioned by the log's sequence number at which what it shows last
// changed, served on its own listener only to holders of a relay key,
// rate-limited per key, answering "unchanged" when the relay already holds
// the current revision. Each fetch updates the relay's record for the
// operations view; a relay that stops fetching raises an alert (25.14).

// CompressionHeader is the header of a feed answer that tells a relay
// whether to compress what it sends to its viewers, "on" or "off": the
// organizer's setting (domain.SettingCompressRelay), which is the one thing
// beside the feed that a relay is told (25.11, design §10.2).
const CompressionHeader = "X-Feed-Compression"

// feedKept is the feed's document as it was last built. Most commands
// change nothing the public sees (a judge's score, a seat, a setting), so
// the document is given a new revision only when its content differs from
// the one kept: a relay, and through it every viewer's phone, is then told
// "unchanged" and downloads nothing (25.7, 25.13). It is built once for each
// state of the log, however many relays fetch, and compressed once.
type feedKept struct {
	mu sync.Mutex
	// seq is the log's sequence the content was last compared at; revision
	// the sequence at which this content was first seen, the feed's revision.
	seq, revision int64
	content       [sha256.Size]byte // of the view without its revision and time
	plain, packed []byte            // the document; packed when it was asked for
}

// feedDocument returns the feed as it stands: whether it is on, the log's
// sequence it was read at, its revision and the document, with its
// compressed form when the relays are sent one.
func (g *Server) feedDocument(ctx context.Context, compress bool) (on bool, seq, rev int64, plain, packed []byte, err error) {
	k := &g.feed
	k.mu.Lock()
	defer k.mu.Unlock()
	err = g.store.View(ctx, store.Requests, func(tx *sql.Tx) error {
		comp, err := domain.GetCompetition(tx)
		if err != nil {
			return err
		}
		if comp == nil || !domain.PublicOptionsOf(comp.Settings).Feed {
			return nil
		}
		on = true
		if seq, err = revision(tx); err != nil {
			return err
		}
		if k.plain != nil && k.seq == seq {
			return nil
		}
		view, err := g.model.BuildResultsView(tx, domain.ResultsOptions{Public: true})
		if err != nil {
			return err
		}
		// The view as built carries neither revision nor time, so that it
		// only differs when its content does.
		body, err := json.Marshal(view)
		if err != nil {
			return err
		}
		if content := sha256.Sum256(body); k.plain == nil || content != k.content {
			generated := time.Now().UTC()
			view.Format, view.FormatVersion, view.Revision, view.Generated = domain.FeedFormat, domain.FeedFormatVersion, seq, &generated
			doc, err := json.Marshal(view)
			if err != nil {
				return err
			}
			k.content, k.revision, k.plain, k.packed = content, seq, doc, nil
		}
		k.seq = seq
		return nil
	})
	if err != nil || !on {
		return on, seq, 0, nil, nil, err
	}
	if compress && k.packed == nil {
		k.packed = httpgz.Pack(k.plain, gzip.DefaultCompression)
	}
	if compress {
		packed = k.packed
	}
	return true, seq, k.revision, k.plain, packed, nil
}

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

// revision is the log's last sequence number, which changes with every
// accepted command. It is read in the transaction that builds what it
// numbers: a view's build is stamped with it, and the feed's revision is the
// one at which its content last changed (25.7, feedKept).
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
	compress := g.Compression().Relay
	on, seq, rev, doc, packed, err := g.feedDocument(r.Context(), compress)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the feed could not be built")
		return
	}
	// The record is of the log's sequence the relay is now current with,
	// whether or not the feed changed at it: "revisions behind" counts what
	// the log has taken since (25.14).
	now := time.Now()
	g.store.Aside(r.Context(), func(tx *sql.Tx) error { return feed.RecordFetch(tx, key.ID, now, seq) })
	g.noteFetch(key.ID, now)
	if !on {
		writeError(w, http.StatusNotFound, "the public feed is off")
		return
	}
	w.Header().Set("X-Feed-Revision", strconv.FormatInt(rev, 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(CompressionHeader, map[bool]string{true: "on", false: "off"}[compress])
	if have, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64); err == nil && have == rev {
		httpgz.Vary(w)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpgz.Write(w, r, http.StatusOK, doc, packed)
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
