package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/skip2/go-qrcode"

	"tpz/internal/auth"
	"tpz/internal/backup"
	"tpz/internal/clock"
	"tpz/internal/command"
	"tpz/internal/domain"
	"tpz/internal/feed"
	"tpz/internal/health"
	"tpz/internal/store"
)

// Server is the gateway for one competition.
type Server struct {
	store   *store.Store
	model   *domain.Model
	handler *command.Handler
	monitor *health.Monitor
	// Address is the address clients open, recorded for 1.3.
	Address string
	// OtherAddresses are the machine's further addresses the server answers
	// on, listed after Address (1.3).
	OtherAddresses []string
	// Version is the application version served, compared with devices'.
	Version string
	// Static serves the client applications for every path outside /api
	// and /ws; nil serves none.
	Static http.Handler
	// Checks are the server's own readiness checks (19.11), set by the
	// program; nil reports them as "check manually".
	Checks health.ServerChecks
	// Backups takes the scheduled and on-demand backups (17.5); nil means
	// none. OnRestore runs after a first-start restore replaced the store
	// (17.6), so that the program can restart what reads it.
	Backups   *backup.Service
	OnRestore func()
	// Advance reports a ring's pending auto-advance: the entry it is to
	// advance from and the instant it is due (ring.Advancer.Due). The ring
	// view of the head judge and organizer carries it (5.12); nil means no
	// view does.
	Advance func(ringID string) (from string, due domain.Instant, ok bool)
	// OnThresholds is told of every threshold change, so that the program
	// can keep them across restarts (19.3).
	OnThresholds func(health.Thresholds)
	// Install is the installation this program runs from, when it runs from
	// one, and OnUpdate hands the program a verified update package the
	// organizer confirmed: the program stops serving, applies it and starts
	// the new version (1.9, design §14). Either unset means the program
	// cannot be updated from the organizer application.
	Install  string
	OnUpdate func(zip string)
	Logf     func(format string, args ...any)

	mu       sync.Mutex
	conns    map[*conn]bool
	presence map[string]*presence // by device id
	jump     clock.JumpDetector
	// The feed's per-key rate limiter and the fetches seen this run (25.5, 25.14).
	feedLimiter *feed.Limiter
	fetches     map[string]time.Time
	// AllowInsecureOrigins lets tests dial without an Origin check.
	AllowInsecureOrigins bool
	// Connections being served, for Close; closing refuses new ones.
	serving  sync.WaitGroup
	closing  bool
	stopping chan struct{} // closed with closing set, for what waits
	// builds counts the views built, for their stamps.
	builds atomic.Int64
	// The passes over the office's connections, and what is kept between
	// them (office.go).
	office office
	kept   struct{ manage, venue, results, public, deductions kept }
	// reloadTold holds who was told to reload for running another version
	// of the applications, so that each is told once (design §6.7).
	reloadTold map[string]bool
	// updating is set once an update was handed to the program.
	updating bool
	// signIns limits the sign-ins a host may get wrong in a row.
	signIns auth.Throttle
	// compression is what the organizer set to be sent compressed
	// (compress.go), and feed the feed's document as it was last built
	// (feed.go).
	compression atomic.Pointer[domain.CompressionOptions]
	feed        feedKept
	// displays is what the organizer set for the displays, and settingsAt the
	// state of the log at which it and compression were read (settings.go).
	displays   atomic.Pointer[domain.DisplayOptions]
	settings   sync.Mutex
	settingsAt int64
	// asks are the judges' asks to reopen their submitted input (asks.go).
	asks asks
	// reopens are the panels reopened as a whole, for the message a judge reads
	// (reopens.go).
	reopens reopens
}

type presence struct {
	conns int
	since time.Time
	gone  time.Time
}

// New makes a gateway. The monitor may be nil in tests that do not need it.
func New(s *store.Store, m *domain.Model, mon *health.Monitor) *Server {
	g := &Server{store: s, model: m, monitor: mon, conns: map[*conn]bool{}, presence: map[string]*presence{}, stopping: make(chan struct{}), Logf: log.Printf}
	g.handler = command.New(s, command.DomainPolicy{}, command.Management{Model: m})
	g.handler.Logf = func(format string, args ...any) { g.Logf(format, args...) }
	domain.DeviceOffline = g.offline
	domain.ServerNow = func() domain.Instant {
		st := s.Now()
		return domain.Instant{Run: st.Run, Mono: st.Mono, Wall: st.Wall}
	}
	s.Subscribe(g.onCommit)
	g.syncPaused()
	g.syncSettings()
	return g
}

// syncPaused tells the monitor whether the competition is paused (19.10),
// at start and whenever the status changes.
func (g *Server) syncPaused() {
	if g.monitor == nil {
		return
	}
	paused := false
	g.store.Read(context.Background(), func(tx *sql.Tx) error {
		if c, _ := domain.GetCompetition(tx); c != nil {
			paused = c.Status == domain.StatusPaused
		}
		return nil
	})
	g.monitor.SetPaused(paused)
}

// Handler returns the HTTP handler: the WebSocket endpoint, the organizer's
// sign-in, the join information and seat codes.
func (g *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", g.serveWS)
	mux.HandleFunc("GET /api/join", g.serveJoin)
	mux.HandleFunc("GET /api/seat-code/{seat}", g.auth(g.serveSeatCode))
	mux.HandleFunc("GET /api/address", g.serveAddress)
	mux.HandleFunc("GET /api/address.png", g.serveAddressCode)
	mux.HandleFunc("GET /api/first-start", g.serveFirstStart)
	mux.HandleFunc("POST /api/first-start", g.serveSetCredential)
	mux.HandleFunc("POST /api/restore", g.serveRestore)
	mux.HandleFunc("POST /api/login", g.serveLogin)
	mux.HandleFunc("POST /api/logout", g.serveLogout)
	mux.HandleFunc("POST /api/password", g.auth(g.servePassword))
	mux.HandleFunc("POST /api/reset", g.auth(g.serveReset))
	mux.HandleFunc("GET /api/time", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, serverTime(g.store.Now()))
	})
	mux.HandleFunc("GET /api/ruleset/{id}/{version}", g.serveRuleset)
	g.organizerRoutes(mux)
	if g.Static != nil {
		mux.Handle("/", g.Static)
	}
	return mux
}

// serveRuleset gives the applications a ruleset definition: the code tables
// with their names per language (8.2, 20.5), the panels, the declared
// content and the presentation. The worked examples are left out.
func (g *Server) serveRuleset(w http.ResponseWriter, r *http.Request) {
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		http.Error(w, "version must be a number", http.StatusBadRequest)
		return
	}
	ref := domain.RulesetRef{ID: r.PathValue("id"), Version: version}
	var def any
	g.store.Read(r.Context(), func(tx *sql.Tx) error {
		d, _ := g.model.Rulesets().Get(tx, ref)
		if d != nil {
			copy := *d
			copy.Examples = nil
			def = &copy
		}
		return nil
	})
	if def == nil {
		http.Error(w, "no such ruleset", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "max-age=3600")
	writeJSON(w, http.StatusOK, def)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeError answers a request with an error: the one shape every endpoint's
// refusal has, a JSON object whose "error" is the message for the user.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// readValue returns what fn reads in one read-only transaction over the
// store. The value is returned with the error, as fn left it.
func readValue[T any](ctx context.Context, s *store.Store, fn func(tx *sql.Tx) (T, error)) (T, error) {
	var out T
	err := s.Read(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = fn(tx)
		return err
	})
	return out, err
}

// requestValue is readValue for a request that may take long, read beside the
// commands (store.Requests).
func requestValue[T any](ctx context.Context, s *store.Store, fn func(tx *sql.Tx) (T, error)) (T, error) {
	var out T
	err := s.View(ctx, store.Requests, func(tx *sql.Tx) error {
		var err error
		out, err = fn(tx)
		return err
	})
	return out, err
}

// asideValue is readValue in a transaction over the aside tables (accounts,
// sessions, relay keys), which the store runs under its writer lock.
func asideValue[T any](ctx context.Context, s *store.Store, fn func(tx *sql.Tx) (T, error)) (T, error) {
	var out T
	err := s.Aside(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = fn(tx)
		return err
	})
	return out, err
}

func (g *Server) serveJoin(w http.ResponseWriter, r *http.Request) {
	info, err := readValue(r.Context(), g.store, func(tx *sql.Tx) (*domain.JoinInfo, error) {
		return domain.GetJoinInfo(tx, g.model.Rulesets())
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot read the competition")
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// serveAddress gives the addresses clients open, the scannable code's path,
// which encodes the first of them (1.3), and the version serving, for the
// organizer application.
func (g *Server) serveAddress(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"addresses": append([]string{g.Address}, g.OtherAddresses...), "code": "/api/address.png", "version": g.Version})
}

func (g *Server) serveAddressCode(w http.ResponseWriter, r *http.Request) {
	png, err := qrcode.Encode(g.Address, qrcode.Medium, 512)
	if err != nil {
		http.Error(w, "cannot render the code", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
}

// serveSeatCode renders the seat's scannable code (4.7): address, ring,
// seat, and the join code where one is set. It is the organizer's: answered
// to anyone, it would give the join code to the devices the code is there to
// keep out (4.14). For the same reason no copy of it is kept.
func (g *Server) serveSeatCode(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	seatID := r.PathValue("seat")
	var target string
	err := g.store.Read(r.Context(), func(tx *sql.Tx) error {
		seat, err := domain.GetSeat(tx, seatID)
		if err != nil || seat == nil {
			return errors.New("no such seat")
		}
		comp, err := domain.GetCompetition(tx)
		if err != nil {
			return err
		}
		code := ""
		if comp != nil {
			code = domain.JoinCodeOf(comp.Settings)
		}
		target = domain.JoinURL(g.Address, seat.RingID, seat.ID, code)
		return nil
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if r.URL.Query().Get("format") == "text" {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintln(w, target)
		return
	}
	png, err := qrcode.Encode(target, qrcode.Medium, 512)
	if err != nil {
		http.Error(w, "cannot render the code", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
}

func (g *Server) serveFirstStart(w http.ResponseWriter, r *http.Request) {
	first, _ := readValue(r.Context(), g.store, func(tx *sql.Tx) (bool, error) {
		return auth.FirstStart(tx)
	})
	writeJSON(w, http.StatusOK, map[string]bool{"first_start": first})
}

type credentials struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (g *Server) serveSetCredential(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !readBodyUpTo(w, r, &c, smallBody, "name and password expected") {
		return
	}
	err := g.store.Aside(r.Context(), func(tx *sql.Tx) error {
		return auth.SetFirstCredential(tx, c.Name, c.Password, time.Now())
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// mayTryPassword says whether a host may have a password looked at now.
// Sign-in is open to every device on the network, so a host that keeps
// getting it wrong is made to wait: its request is answered here, with why.
// Ask once for each request, since an attempt counts from when it is allowed.
func (g *Server) mayTryPassword(w http.ResponseWriter, host string, now time.Time, why string) bool {
	ok, wait := g.signIns.Allow(host, now)
	if !ok {
		seconds := int(wait/time.Second) + 1
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("%s; try again in %d seconds", why, seconds))
	}
	return ok
}

func (g *Server) serveLogin(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !readBodyUpTo(w, r, &c, smallBody, "name and password expected") {
		return
	}
	host, now := remoteHost(r.RemoteAddr), time.Now()
	if !g.mayTryPassword(w, host, now, "too many sign-ins from this device did not succeed") {
		return
	}
	token, err := auth.Login(r.Context(), g.store, c.Name, c.Password, now)
	switch {
	case err == nil:
		g.signIns.Succeeded(host)
		writeJSON(w, http.StatusOK, map[string]string{"session": token})
	case errors.Is(err, auth.ErrFirstStart):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrBadCredential):
		writeError(w, http.StatusUnauthorized, err.Error())
	default:
		g.Logf("sign-in: %v", err)
		writeError(w, http.StatusInternalServerError, "the server could not sign you in; try again")
	}
}

func (g *Server) serveLogout(w http.ResponseWriter, r *http.Request) {
	token := bearer(r)
	err := g.store.Aside(r.Context(), func(tx *sql.Tx) error { return auth.Logout(tx, token) })
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type passwordChange struct {
	Current  string `json:"current"`
	Password string `json:"password"`
}

// servePassword sets a new password for the signed-in organizer, who gives
// the current one (21.8): a session alone, which may have been overheard
// (21.5), is not enough to take the account. Wrong current passwords count
// against the host as sign-ins that did not succeed do, so that a session is
// no way round the limit on guessing. Every other session of the account
// ends, and their connections with them.
func (g *Server) servePassword(w http.ResponseWriter, r *http.Request) {
	var c passwordChange
	if !readBodyUpTo(w, r, &c, smallBody, "the current and the new password expected") {
		return
	}
	host := remoteHost(r.RemoteAddr)
	if !g.mayTryPassword(w, host, time.Now(), "too many passwords from this device were wrong") {
		return
	}
	user, _ := r.Context().Value(userKey{}).(string)
	ended, err := auth.Change(r.Context(), g.store, user, c.Current, c.Password, bearer(r))
	switch {
	case err == nil:
		g.signIns.Succeeded(host)
		g.Logf("organizer %s changed the account's password from %s; %d other sessions ended", user, host, ended)
		g.closeEndedSessions(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ended": ended})
	case errors.Is(err, auth.ErrBadCredential):
		// Not 401, which is what a request without a session gets.
		writeError(w, http.StatusForbidden, "the current password is wrong")
	case errors.Is(err, auth.ErrWeakPassword):
		// Refused before the current password was looked at, so it proves
		// nothing about the host and its count stays.
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		g.Logf("change of password: %v", err)
		writeError(w, http.StatusInternalServerError, "the server could not change the password; try again")
	}
}

// closeEndedSessions closes the connections of organizers whose session has
// ended (21.4, 21.8). A connection is asked for its session once, when it
// says hello, so without this a session that was signed out, or ended by a
// change of password, would go on receiving views and sending commands for
// as long as its connection stayed open. The sessions are read from the
// store each time, because `tpz passwd` ends them from another process: the
// tick asks, and a change of password here asks at once. A server with no
// organizer connected reads nothing.
func (g *Server) closeEndedSessions(ctx context.Context) {
	g.mu.Lock()
	var conns []*conn
	for c := range g.conns {
		if c.peer().organizer {
			conns = append(conns, c)
		}
	}
	g.mu.Unlock()
	if len(conns) == 0 {
		return
	}
	// Read after the connections were listed: a session one of them said
	// hello with was open before this read, so one missing from it has ended.
	open, err := readValue(ctx, g.store, func(tx *sql.Tx) (map[string]bool, error) {
		return auth.OpenSessions(tx)
	})
	if err != nil {
		g.Logf("reading the sessions: %v", err)
		return
	}
	for _, c := range conns {
		if p := c.peer(); !open[p.session] {
			g.Logf("organizer %s: the session ended; its connection from %s is closed", p.actor.ID, c.remote)
			// At once, with no closing handshake to send commands during. The
			// client connects again by itself and is told why at its hello.
			c.ws.CloseNow()
		}
	}
}

// serveWS accepts a connection and runs it until it closes.
func (g *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	opts := &websocket.AcceptOptions{}
	if g.AllowInsecureOrigins {
		opts.InsecureSkipVerify = true
	}
	// Per-message compression for a client that offers it, as every browser
	// since the baseline does (D16): the views are JSON and the large ones
	// shrink to a tenth (22.1). Each message stands alone (no context kept
	// between them), so a connection holds no compressor while it is quiet,
	// and messages under 512 bytes, the heartbeats, go as they are. The
	// connection keeps what it agreed here; the organizer's setting is asked
	// for the next one.
	if g.Compression().WebSocket {
		opts.CompressionMode = websocket.CompressionNoContextTakeover
	}
	ws, err := websocket.Accept(w, r, opts)
	if err != nil {
		return
	}
	c := newConn(g, ws)
	c.remote = remoteHost(r.RemoteAddr)
	g.mu.Lock()
	if g.closing {
		g.mu.Unlock()
		ws.CloseNow()
		return
	}
	g.conns[c] = true
	g.serving.Add(1)
	g.mu.Unlock()
	defer g.serving.Done()
	c.run(r.Context())
	g.mu.Lock()
	delete(g.conns, c)
	g.mu.Unlock()
	c.close()
}

// Close ends every connection and waits for their handlers and for the
// office's pass to finish, so that nothing of the gateway reads the store afterwards. The program calls
// it once it has stopped accepting requests: at exit, and before it hands
// over to another version of itself (design §14), when the process lives on
// with the store closed. Clients see what they see when a server stops and
// reconnect by themselves (17.3).
func (g *Server) Close() {
	g.mu.Lock()
	if !g.closing {
		g.closing = true
		close(g.stopping)
	}
	conns := make([]*conn, 0, len(g.conns))
	for c := range g.conns {
		conns = append(conns, c)
	}
	g.mu.Unlock()
	for _, c := range conns {
		c.ws.CloseNow()
	}
	done := make(chan struct{})
	go func() { g.serving.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		g.Logf("closing: some connections did not end in time")
	}
}

// ---- presence ----

func (g *Server) connected(device string) {
	g.mu.Lock()
	p := g.presence[device]
	if p == nil {
		p = &presence{}
		g.presence[device] = p
	}
	p.conns++
	if p.conns == 1 {
		p.since = time.Now()
	}
	g.mu.Unlock()
}

func (g *Server) disconnected(device string) {
	g.mu.Lock()
	if p := g.presence[device]; p != nil {
		p.conns--
		if p.conns <= 0 {
			p.conns, p.gone = 0, time.Now()
		}
	}
	g.mu.Unlock()
}

// IsConnected reports whether a device has a connection.
func (g *Server) IsConnected(device string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.presence[device]
	return p != nil && p.conns > 0
}

// offline is domain.DeviceOffline: how long a device has had no connection.
func (g *Server) offline(device string) (time.Duration, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.presence[device]
	if p == nil {
		return 0, false
	}
	if p.conns > 0 {
		return 0, true
	}
	return time.Since(p.gone), true
}

// ---- commits and view refresh ----

// onCommit refreshes the views a commit can have touched, and raises the
// organizer alert for a head judge handover (4.9).
//
// The settings that are kept are read before the refresh, and that order is
// not to be turned round. Two commits are followed up at once. The refresh of
// a routine's input passes its ring's display over when the kept options do
// not have the display show the input (scopeOf), and it may find them as they
// were a moment before a change that turned them on. That is right only
// because the refresh of that change, which builds every display, begins
// when the new options are kept: an input whose refresh found the old ones
// was committed before that, so the build shows it. With the options read
// after the
// refresh, the display it builds can be older than the input while the
// input's refresh still finds the old options, and the display is left
// without the input until its ring's next change (16.2;
// display-refresh-design.md §4).
func (g *Server) onCommit(entries []store.Entry) {
	for _, e := range entries {
		if e.Kind == "seat.claim" || e.Kind == "seat.assign" {
			if g.monitor != nil {
				g.headJudgeHandover(e)
			}
			g.tellReplaced(e)
		}
		if e.Kind == "entry.update" || e.Kind == "event.update" {
			g.tellLiveChange(e)
		}
		if e.Kind == "competition.status" || e.Kind == domain.KindCompetitionReset {
			g.syncPaused()
		}
		if e.Kind == "competition.create" || e.Kind == "competition.update" {
			g.syncSettings()
		}
		g.askAnswered(e)
		g.noteReopen(e)
	}
	g.refresh(g.scopeOf(entries))
}

// scope names the rings a change can have touched (22.2): with 120
// devices, recomputing every connection's views on every commit would cost
// more than the commit itself, so a change scoped to a ring refreshes that
// ring's devices and display. all refreshes every ring's; neither all nor
// rings refreshes none, which is what the tick's health figures need. The
// office's views, which span rings, follow every change by themselves.
//
// seatless says that the change can show on a device that holds no seat. Such
// a device has its own status and the join screen's list: the competition,
// the rings, their seats and who holds them, and the panel positions under
// the layout of each ring's current event. Nothing a routine is judged with
// is among them, and that is nearly every command of a day: with it a ring's
// every score was a refresh of every idle tablet in the hall.
//
// displays are the rings, among those touched, on whose display the change can
// show. A ring's display is passed over for a routine's input that the
// displays' options keep off it (domain.DisplayShows): its view would be built,
// late in the day in some thirty queries, to read the same as before, ahead of
// the views the ring's judges wait for. The head judge and the seats follow
// every input.
//
// judged are the rings, among those touched, in whose judges' earlier results
// the change can show (7.12, domain.JudgedShows): they are read for the whole
// event, and an input changes nothing of them.
type scope struct {
	all      bool
	rings    map[string]bool
	seatless bool
	displays map[string]bool
	judged   map[string]bool
}

// ringScope is the scope of a change to the rings given that can show on their
// displays and in their judges' earlier results.
func ringScope(rings ...string) scope {
	sc := scope{rings: map[string]bool{}, displays: map[string]bool{}, judged: map[string]bool{}}
	for _, ring := range rings {
		sc.touch(ring, true, true)
	}
	return sc
}

// touch adds a ring to the scope, its display when the change can show on it,
// and its judges' earlier results when it can show in them.
func (sc *scope) touch(ring string, display, judged bool) {
	sc.rings[ring] = true
	if display {
		sc.displays[ring] = true
	}
	if judged {
		sc.judged[ring] = true
	}
}

// scopeOf derives the scope of a batch of log entries from what each
// command targets: a ring, a seat (whose ring is read), a routine (whose
// event's ring is read); anything else is competition-wide. So is a change
// whose ring could not be read: a scope that is too wide costs a little
// work, and one that is too narrow leaves a ring's screens showing what is
// no longer so until its next change.
//
// A ring's display is in the scope when any one command of the batch can show
// on it: every kind but a routine's input that the displays' options, as they
// are kept, keep off the display. The options must be no older than the batch
// (see onCommit).
func (g *Server) scopeOf(entries []store.Entry) scope {
	sc := ringScope()
	shown := g.displayOptions()
	err := g.store.Read(context.Background(), func(tx *sql.Tx) error {
		for _, e := range entries {
			if sc.all {
				return nil
			}
			kind := e.Kind
			switch {
			case strings.HasPrefix(kind, "ring."), strings.HasPrefix(kind, "pair."), strings.HasPrefix(kind, "layout."), kind == "display.mode":
				sc.touch(e.Target, true, true)
				sc.seatless = true
			case strings.HasPrefix(kind, "seat."):
				sc.seatless = true
				s, _ := domain.GetSeat(tx, e.Target)
				if s == nil {
					sc.all = true
					break
				}
				sc.touch(s.RingID, true, true)
				var p struct {
					MovedFrom string `json:"moved_from"`
				}
				if json.Unmarshal(e.Payload, &p) == nil && p.MovedFrom != "" {
					from, err := domain.GetSeat(tx, p.MovedFrom)
					if err != nil {
						return err
					}
					if from != nil {
						sc.touch(from.RingID, true, true)
					}
				}
			case kind == "score.submit", strings.HasPrefix(kind, "checklist."), kind == "publish", kind == "reopen", kind == "marks.done",
				strings.HasPrefix(kind, "mark."), strings.HasPrefix(kind, "adjustment."), strings.HasPrefix(kind, "timer."), strings.HasPrefix(kind, "panel."):
				// What a routine is judged with: none of it moves a ring to
				// another entry, changes a seat or a layout, or is shown to
				// a device without a seat (see scope).
				en, _ := domain.GetEntry(tx, e.Target)
				var ev *domain.Event
				if en != nil {
					ev, _ = domain.GetEvent(tx, en.EventID)
				}
				if ev == nil {
					sc.all = true
					break
				}
				sc.touch(ev.RingID, domain.DisplayShows(kind, shown), domain.JudgedShows(kind))
			default:
				sc.all = true
			}
		}
		return nil
	})
	if err != nil {
		g.Logf("reading what a change touched: %v; refreshing every view", err)
		sc.all = true
	}
	return sc
}

// refreshDevice refreshes after a device connected, disconnected or
// answered: its ring's connections, and the organizer's.
func (g *Server) refreshDevice(device string) {
	sc := ringScope()
	seat, err := g.seatOf(context.Background(), device)
	if err != nil {
		// Its ring is not known, so every ring's views are looked at.
		sc.all = true
	} else if seat != nil {
		sc.touch(seat.RingID, true, true)
	}
	g.refresh(sc)
}

// RefreshRing refreshes one ring's connections, and the organizer's, after
// something outside the log changed what their views show: an auto-advance
// armed for the ring (5.12). A view that reads the same is not sent again.
func (g *Server) RefreshRing(ringID string) {
	sc := ringScope()
	sc.touch(ringID, true, false) // earlier results are the log's alone
	g.refresh(sc)
}

// refreshOrganizers refreshes the office's connections only, after something
// that no ring is shown.
func (g *Server) refreshOrganizers() { g.askOffice() }

// refresh recomputes and pushes the views of the rings' connections in scope,
// and then asks for a pass over the office's. It runs on the goroutine that
// committed, so the next command of that connection waits for it, and the
// order is that of who is waited for: the head judge, the ring's display, the
// other seats.
func (g *Server) refresh(sc scope) {
	g.refreshRings(sc)
	g.askOffice()
}

func (g *Server) refreshRings(sc scope) {
	if !sc.all && len(sc.rings) == 0 {
		return
	}
	g.mu.Lock()
	conns := make([]*conn, 0, len(g.conns))
	for c := range g.conns {
		conns = append(conns, c)
	}
	g.mu.Unlock()
	cache := g.newViewCache()
	cache.unjudged = map[string]bool{}
	if !sc.all {
		for ring := range sc.rings {
			cache.unjudged[ring] = !sc.judged[ring]
		}
	}
	var order [3][]*conn // the head judges, the displays, the rest
	for _, c := range conns {
		p := c.peer()
		switch {
		case p.office():
		case p.display != "":
			if sc.all || sc.displays[p.display] {
				order[1] = append(order[1], c)
			}
		case p.device != "":
			// A seated device follows its ring; a device without a seat
			// follows the changes that can show on it (see scope), in
			// whatever ring. Every device follows every change when the
			// seats could not be read.
			seat := cache.seats[p.device]
			switch {
			case seat == nil && cache.seats != nil && !sc.all && !sc.seatless:
			case seat != nil && !sc.all && !sc.rings[seat.RingID]:
			case seat != nil && seat.Kind == domain.SeatHead:
				order[0] = append(order[0], c)
			default:
				order[2] = append(order[2], c)
			}
		}
	}
	for _, c := range slices.Concat(order[:]...) {
		c.refresh(cache)
	}
}

// tellLiveChange notifies a ring's head judge of a confirmed organizer
// change to its current routine (13.4).
func (g *Server) tellLiveChange(e store.Entry) {
	var lc domain.LiveChange
	if json.Unmarshal(e.Payload, &lc) != nil || lc.AffectsRing == "" || g.monitor == nil {
		return
	}
	head := g.headJudgeSeat(context.Background(), lc.AffectsRing)
	if head == nil {
		return
	}
	what := "the current entry"
	if e.Kind == "event.update" {
		what = "the current event"
	}
	n := g.monitor.Notify(head.Device, "message", fmt.Sprintf("The organizer changed %s while it is on the floor (%s).", what, e.Actor.ID))
	g.deliver(head.Device, n)
}

// tellReplaced sends the replaced notice to the device a handover displaced.
func (g *Server) tellReplaced(e store.Entry) {
	var p struct {
		Replaced string `json:"replaced"`
		When     string `json:"when"`
	}
	if json.Unmarshal(e.Payload, &p) != nil || p.Replaced == "" || p.When == "next-event" {
		return
	}
	for _, c := range g.connectionsOf(p.Replaced) {
		c.markReplaced()
	}
}

func (g *Server) headJudgeHandover(e store.Entry) {
	var p struct {
		Seat     string `json:"seat"`
		Device   string `json:"device"`
		Replaced string `json:"replaced"`
		Ground   string `json:"ground"`
		When     string `json:"when"`
	}
	if json.Unmarshal(e.Payload, &p) != nil || p.Replaced == "" || p.When == "next-event" {
		return
	}
	var seat *domain.Seat
	var ring string
	g.store.Read(context.Background(), func(tx *sql.Tx) error {
		seat, _ = domain.GetSeat(tx, p.Seat)
		if seat != nil {
			if r, _ := domain.GetRing(tx, seat.RingID); r != nil {
				ring = r.Name
			}
		}
		return nil
	})
	if seat == nil || seat.Kind != domain.SeatHead {
		return
	}
	ground := "by the organizer"
	if p.Ground != "" {
		ground = p.Ground
	}
	g.monitor.Raise(health.Alert{Kind: "handover", Seat: seat.Label(), Ring: ring, Device: p.Device,
		Message: fmt.Sprintf("head judge seat of %s moved from device %s to %s (%s)", ring, p.Replaced, p.Device, ground)})
}

// refreshAll recomputes the subscribed views of every connection. Views are
// computed once per distinct key per refresh and shared.
func (g *Server) refreshAll() { g.refresh(scope{all: true}) }

// Tick runs the periodic work: the monitor's evaluation and the server's
// own clock jump detection (6.6). The server program calls it every
// heartbeat interval.
func (g *Server) Tick() {
	now := g.store.Now()
	if j := g.jump.Observe(now); j != 0 && g.monitor != nil {
		g.Logf("server wall clock corrected by %s (monotonic time unaffected)", j)
		g.monitor.Raise(health.Alert{Kind: "server-clock", Message: fmt.Sprintf("the server's wall clock was corrected by %s; results are unaffected", j.Round(time.Millisecond))})
	}
	if g.monitor != nil {
		g.monitor.Tick()
	}
	g.checkRelays()
	g.closeEndedSessions(context.Background())
	if g.Backups != nil {
		g.store.Read(context.Background(), func(tx *sql.Tx) error { g.configureBackups(tx); return nil })
		g.Backups.Tick(context.Background())
		g.checkBackups()
	}
	// Only the health figures changed: the organizer's operations view (19.2).
	g.refreshOrganizers()
}

// resultsPublic reads whether results are public (15.7).
func (g *Server) resultsPublic(tx *sql.Tx) bool {
	comp, _ := domain.GetCompetition(tx)
	return comp != nil && domain.PublicOptionsOf(comp.Settings).Results
}

// Connections counts open connections.
func (g *Server) Connections() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.conns)
}
