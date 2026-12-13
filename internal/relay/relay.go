// Package relay is relay mode (Requirement 25.8–25.13, 25.16; design
// §10.2): the same program on a separate machine fetches the public feed
// from the scoring server at its own interval, keeps a local copy on disk
// and serves the public results application to its own clients from that
// copy. It holds no store, no judging and no management, and has no handler
// that forwards, proxies or rewrites any request towards the feed address:
// its only outbound traffic is its own fetch (25.9).
package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
)

// Config is the relay's own configuration (25.11, 1.4): everything it
// needs, with working defaults except the feed address and the key. It is
// separate from the competition's settings, which the relay never sees.
type Config struct {
	// Feed is the server's feed address, such as http://10.0.0.5:8081/feed.
	Feed string `yaml:"feed"`
	// Key is the relay key the organizer issued.
	Key string `yaml:"key"`
	// Interval is how often the relay checks for changes (25.10).
	Interval time.Duration `yaml:"interval"`
	// Stale is how old the copy may be before viewers see it marked stale (25.11).
	Stale time.Duration `yaml:"stale"`
	// Listen is the public web address, which may name one interface (25.6).
	Listen string `yaml:"listen"`
	// Copy is the file the local copy is written to, kept across restarts.
	Copy string `yaml:"copy"`
}

// DefaultConfig is the configuration with every default filled.
func DefaultConfig() Config {
	return Config{Interval: 2 * time.Second, Stale: 30 * time.Second, Listen: ":8082", Copy: "relay-feed.json"}
}

// LoadConfig reads a YAML configuration file over the defaults. A missing
// file is not an error: the flags may supply everything.
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	if path == "" {
		return cfg, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	return cfg.withDefaults(), nil
}

func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Interval <= 0 {
		c.Interval = d.Interval
	}
	if c.Stale <= 0 {
		c.Stale = d.Stale
	}
	if c.Listen == "" {
		c.Listen = d.Listen
	}
	if c.Copy == "" {
		c.Copy = d.Copy
	}
	return c
}

// Validate checks the configuration a relay can start with.
func (c Config) Validate() error {
	if c.Feed == "" {
		return errors.New("the feed address is required (-feed or feed: in the configuration)")
	}
	if !strings.HasPrefix(c.Feed, "http://") && !strings.HasPrefix(c.Feed, "https://") {
		return errors.New("the feed address must start with http:// or https://")
	}
	if c.Key == "" {
		return errors.New("the relay key is required (-key or key: in the configuration)")
	}
	return nil
}

// Copy is the local copy of the feed as written to disk: the revision, when
// it was fetched and the feed document itself.
type Copy struct {
	Revision int64           `json:"revision"`
	Fetched  time.Time       `json:"fetched"`
	Feed     json.RawMessage `json:"feed"`
}

// Status is the relay's state for its status page and the CLI.
type Status struct {
	Revision  int64      `json:"revision"`
	Fetched   *time.Time `json:"fetched,omitempty"`
	Contact   *time.Time `json:"contact,omitempty"`
	Stale     bool       `json:"stale"`
	StaleS    float64    `json:"stale_after_s"`
	IntervalS float64    `json:"interval_s"`
	LastError string     `json:"last_error,omitempty"`
	Failures  int        `json:"failures,omitempty"`
}

// Relay is a running relay.
type Relay struct {
	cfg    Config
	client *http.Client
	static http.Handler
	Logf   func(format string, args ...any)
	now    func() time.Time

	mu        sync.Mutex
	copy      *Copy
	contact   time.Time // last successful contact with the feed, 200 or 304
	failures  int
	lastError string
}

// New makes a relay; static serves the public results application for
// every path the relay does not handle itself (nil serves none).
func New(cfg Config, static http.Handler) *Relay {
	cfg = cfg.withDefaults()
	return &Relay{cfg: cfg, static: static, client: &http.Client{Timeout: 10 * time.Second}, Logf: func(string, ...any) {}, now: time.Now}
}

// SetClock replaces the clock, for tests.
func (r *Relay) SetClock(now func() time.Time) { r.mu.Lock(); r.now = now; r.mu.Unlock() }

// Config returns the configuration in use.
func (r *Relay) Config() Config { return r.cfg }

// Load reads the local copy left by an earlier run (25.11).
func (r *Relay) Load() error {
	b, err := os.ReadFile(r.cfg.Copy)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var c Copy
	if err := json.Unmarshal(b, &c); err != nil {
		return fmt.Errorf("%s: %w", r.cfg.Copy, err)
	}
	r.mu.Lock()
	r.copy = &c
	r.mu.Unlock()
	return nil
}

// Run fetches at the configured interval until the context ends, backing
// off while the feed is unreachable and resuming by itself (25.10, 25.11).
func (r *Relay) Run(ctx context.Context) {
	for {
		err := r.FetchOnce(ctx)
		delay := r.cfg.Interval
		if err != nil {
			r.mu.Lock()
			n := r.failures
			r.mu.Unlock()
			for i := 1; i < n && delay < 30*time.Second; i++ {
				delay *= 2
			}
			if delay > 30*time.Second {
				delay = 30 * time.Second
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

type feedHead struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"format_version"`
	Revision      int64  `json:"revision"`
}

// FetchOnce asks the feed for anything newer than the copy held, writes a
// new copy to disk before serving it, and records contact or failure.
func (r *Relay) FetchOnce(ctx context.Context) error {
	r.mu.Lock()
	have := int64(0)
	if r.copy != nil {
		have = r.copy.Revision
	}
	r.mu.Unlock()
	sep := "?"
	if strings.Contains(r.cfg.Feed, "?") {
		sep = "&"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", r.cfg.Feed+sep+"revision="+strconv.FormatInt(have, 10), nil)
	if err != nil {
		return r.failed(err)
	}
	req.Header.Set("Authorization", "Bearer "+r.cfg.Key)
	req.Header.Set("User-Agent", "tpz-relay")
	resp, err := r.client.Do(req)
	if err != nil {
		return r.failed(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return r.failed(err)
	}
	switch resp.StatusCode {
	case http.StatusNotModified:
		r.mu.Lock()
		r.contact, r.failures, r.lastError = r.now(), 0, ""
		r.mu.Unlock()
		return nil
	case http.StatusOK:
	default:
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal(body, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return r.failed(fmt.Errorf("the feed answered %d: %s", resp.StatusCode, e.Error))
	}
	var head feedHead
	if err := json.Unmarshal(body, &head); err != nil {
		return r.failed(fmt.Errorf("the feed is not readable: %w", err))
	}
	if head.Format != "tpz-feed" {
		return r.failed(fmt.Errorf("the answer is not a feed (format %q)", head.Format))
	}
	if head.FormatVersion > 1 {
		return r.failed(fmt.Errorf("the feed is format version %d, newer than this relay reads", head.FormatVersion))
	}
	now := r.now()
	c := &Copy{Revision: head.Revision, Fetched: now, Feed: json.RawMessage(bytes.TrimSpace(body))}
	if err := r.write(c); err != nil {
		return r.failed(fmt.Errorf("writing the local copy: %w", err))
	}
	r.mu.Lock()
	r.copy, r.contact, r.failures, r.lastError = c, now, 0, ""
	r.mu.Unlock()
	r.Logf("feed revision %d fetched", c.Revision)
	return nil
}

func (r *Relay) failed(err error) error {
	r.mu.Lock()
	r.failures++
	first := r.failures == 1
	r.lastError = err.Error()
	r.mu.Unlock()
	if first {
		r.Logf("feed unreachable: %v (serving the last copy)", err)
	}
	return err
}

// write writes the copy to a temporary file and renames it into place, so
// a crash mid-write leaves the previous copy intact.
func (r *Relay) write(c *Copy) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(r.cfg.Copy); dir != "" {
		os.MkdirAll(dir, 0o755)
	}
	tmp := r.cfg.Copy + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, r.cfg.Copy)
}

// Status reports the relay's state.
func (r *Relay) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status()
}

func (r *Relay) status() Status {
	s := Status{StaleS: r.cfg.Stale.Seconds(), IntervalS: r.cfg.Interval.Seconds(), LastError: r.lastError, Failures: r.failures, Stale: true}
	if r.copy != nil {
		s.Revision = r.copy.Revision
		f := r.copy.Fetched
		s.Fetched = &f
	}
	if !r.contact.IsZero() {
		c := r.contact
		s.Contact = &c
		s.Stale = r.now().Sub(r.contact) > r.cfg.Stale
	}
	return s
}

// Handler serves the relay: its state for the public application, its
// status, and the application's files. Nothing else: an unknown path is
// 404, and no path reaches the feed address (25.9).
func (r *Relay) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /relay/state", r.serveState)
	mux.HandleFunc("GET /relay/status", func(w http.ResponseWriter, req *http.Request) {
		writeJSON(w, http.StatusOK, r.Status())
	})
	if r.static != nil {
		mux.Handle("/", r.static)
	}
	return mux
}

// serveState answers the public application's poll: "unchanged" when it
// names the revision held, else the copy with its freshness (25.11).
func (r *Relay) serveState(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	c := r.copy
	st := r.status()
	r.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	if c != nil {
		w.Header().Set("X-Relay-Revision", strconv.FormatInt(c.Revision, 10))
	}
	w.Header().Set("X-Relay-Stale", strconv.FormatBool(st.Stale))
	if have, err := strconv.ParseInt(req.URL.Query().Get("revision"), 10, 64); err == nil && c != nil && have == c.Revision && have != 0 {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	out := struct {
		Status
		Feed json.RawMessage `json:"feed,omitempty"`
	}{Status: st}
	if c != nil {
		out.Feed = c.Feed
	}
	writeJSON(w, http.StatusOK, out)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
