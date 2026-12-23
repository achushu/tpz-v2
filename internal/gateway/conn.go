package gateway

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"tpz/internal/auth"
	"tpz/internal/command"
	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/store"
)

// conn is one client connection: one reader, one ordered writer (16.3), and
// its subscriptions with the revision each has reached.
type conn struct {
	g   *Server
	ws  *websocket.Conn
	out chan []byte

	// remote is the host the connection came from, set before it is served.
	remote string

	mu sync.Mutex
	// is is who the connection is: set once, by hello, and read through peer.
	is     peer
	subs   map[string]*subscription
	closed bool
	// replaced is set when another device took this device's seat (4.9).
	replaced bool
}

// peer is who a connection is, as its hello established; nothing of it
// changes afterwards. The connection's own goroutine sets it and others read
// it (the goroutine that committed a command and pushes the views, the
// tick, another connection's notice), so it is read whole through conn.peer,
// under the connection's lock, and never field by field.
type peer struct {
	hello     bool
	actor     store.Actor
	device    string // device id, "" for an organizer or display
	organizer bool
	session   string // an organizer's session, by auth.Session.ID
	display   string // ring id when a display
	public    bool   // the public results application (15.7)
}

// peer returns who the connection is; the zero peer before hello.
func (c *conn) peer() peer {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.is
}

// seated is the actor the peer acts as when its device holds the seat given,
// or none: the seat for a seated device, the bare device without one, and
// for an organizer, display or public connection what hello made it.
func (p peer) seated(seat *domain.Seat) store.Actor {
	switch {
	case p.organizer || p.device == "":
		return p.actor
	case seat != nil:
		return store.Actor{Kind: store.ActorSeat, ID: seat.ID}
	}
	return store.Actor{Kind: store.ActorDevice, ID: p.device}
}

// subscription is how far a connection has come with one view: the revision
// and the data it was last sent, and the stamp of the newest build it was
// offered, which is what is compared with the next (see deliver).
type subscription struct {
	revision int
	last     json.RawMessage
	stamp    stamp
}

// stamp says how new the state is that a view was built from: the log's last
// sequence number in the build's own read, and the build's place among the
// builds, which settles what the log does not know (a seat's connection, a
// pending advance).
type stamp struct {
	seq   int64
	build int64
}

func (s stamp) before(t stamp) bool {
	if s.seq != t.seq {
		return s.seq < t.seq
	}
	return s.build < t.build
}

// built is a view as it was built, with the stamp of its build.
type built struct {
	data  json.RawMessage
	stamp stamp
}

const maxMessage = 512 << 10

func newConn(g *Server, ws *websocket.Conn) *conn {
	ws.SetReadLimit(maxMessage)
	return &conn{g: g, ws: ws, out: make(chan []byte, 256), subs: map[string]*subscription{}}
}

// run reads messages until the connection ends; the writer goroutine drains
// out in order.
func (c *conn) run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go c.writer(ctx)
	for {
		_, data, err := c.ws.Read(ctx)
		if err != nil {
			return
		}
		c.handle(ctx, data)
	}
}

func (c *conn) writer(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-c.out:
			if !ok {
				return
			}
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.ws.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				c.ws.Close(websocket.StatusPolicyViolation, "write failed")
				return
			}
		}
	}
}

// send queues a message; a client that cannot keep up is disconnected
// rather than allowed to block the others (16.11).
func (c *conn) send(m Outbound) {
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	c.mu.Lock()
	queued := c.queue(b)
	c.mu.Unlock()
	if !queued {
		c.tooSlow()
	}
}

// queue puts a message on the connection's way out, with its lock held, so
// that what decides a message's place in the order and its taking that place
// can be one step (16.3). It never waits. False means that the client cannot
// keep up: the connection counts as closed from then on, and the caller lets
// go of the lock and calls tooSlow.
func (c *conn) queue(b []byte) bool {
	if c.closed {
		return true
	}
	select {
	case c.out <- b:
		return true
	default:
		c.closed = true
		return false
	}
}

// tooSlow closes a connection whose queue is full, without its lock.
func (c *conn) tooSlow() {
	actor := c.peer().actor
	c.g.Logf("connection %s/%s too slow; closing", actor.Kind, actor.ID)
	// CloseNow, not Close: the closing handshake waits for the writer, which
	// is the one stuck on this client, and then for the client's answer, some
	// ten seconds in all. Messages are sent wherever views are pushed, the
	// committing goroutine included, so that wait would be every other
	// client's.
	c.ws.CloseNow()
}

func (c *conn) fail(msg string) {
	c.send(Outbound{Type: MsgError, Message: msg})
}

// refuse writes an error straight to the socket and closes the connection,
// so that the reason reaches the client before the close.
func (c *conn) refuse(msg string) {
	b, _ := json.Marshal(Outbound{Type: MsgError, Message: msg})
	wctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.ws.Write(wctx, websocket.MessageText, b)
	c.ws.Close(websocket.StatusPolicyViolation, msg)
}

func (c *conn) close() {
	c.mu.Lock()
	wasHello, device, display := c.is.hello, c.is.device, c.is.display
	c.closed = true
	c.mu.Unlock()
	if wasHello && device != "" {
		c.g.disconnected(device)
		if c.g.monitor != nil {
			c.g.monitor.Disconnected(device)
		}
		c.g.refreshDevice(device)
	}
	if display != "" && c.g.monitor != nil {
		c.g.monitor.DisplayDisconnected(display, c.remote)
	}
}

// handle processes one message. A panic or an unusable message is reported
// to this connection only (16.11).
func (c *conn) handle(ctx context.Context, data []byte) {
	defer func() {
		if r := recover(); r != nil {
			actor := c.peer().actor
			c.g.Logf("connection %s/%s: panic handling a message: %v; %s", actor.Kind, actor.ID, r, debug.Stack())
			c.fail("the server could not handle that message")
		}
	}()
	var in Inbound
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		c.fail("message is not valid JSON of a known shape")
		return
	}
	if !c.peer().hello && in.Type != MsgHello {
		c.fail("say hello first")
		return
	}
	switch in.Type {
	case MsgHello:
		c.handleHello(ctx, in)
	case MsgCommand:
		c.handleCommand(ctx, in)
	case MsgSubscribe:
		c.handleSubscribe(in.Views)
	case MsgSnapshot:
		c.sendSnapshot(in.View)
	case MsgHeartbeat:
		c.handleHeartbeat(in)
	case MsgAck:
		// Applied revisions reach the monitor through the heartbeat figures;
		// a bare ack needs nothing.
	case MsgNotice:
		c.handleNotice(ctx, in)
	default:
		c.fail(fmt.Sprintf("unknown message type %q", in.Type))
	}
}

// handleHello authenticates the connection: an organizer session, a display,
// a known device presenting its secret, or a new device, which is issued its
// identity (4.6).
func (c *conn) handleHello(ctx context.Context, in Inbound) {
	if c.peer().hello {
		c.fail("hello was already said")
		return
	}
	welcome := Outbound{Type: MsgWelcome, Server: serverTime(c.g.store.Now()), Run: c.g.store.Now().Run}
	p := peer{hello: true}
	switch {
	case in.Session != "":
		sess, err := asideValue(ctx, c.g.store, func(tx *sql.Tx) (*auth.Session, error) {
			return auth.Authenticate(tx, in.Session, time.Now())
		})
		if err != nil {
			c.refuse("the session is not signed in")
			return
		}
		p.organizer, p.session, p.actor = true, sess.ID, store.Actor{Kind: store.ActorUser, ID: sess.User}
	case in.Display != "":
		p.display, p.actor = in.Display, store.Actor{Kind: store.ActorDevice, ID: "display"}
		welcome.Ring = in.Display
	case in.Public:
		p.public, p.actor = true, store.Actor{Kind: store.ActorDevice, ID: "public"}
	default:
		id, secret, err := c.g.identify(ctx, in)
		if err != nil {
			c.refuse(err.Error())
			return
		}
		// A device registered just now holds no seat. One that was known is
		// returned to its seat (4.8), and a seat that could not be read is
		// not the same as none: the device is refused and says hello again.
		var seat *domain.Seat
		if secret == "" {
			if seat, err = c.g.seatOf(ctx, id); err != nil {
				c.g.Logf("device %s: reading its seat: %v", id, err)
				c.refuse(errUnreadable.Error())
				return
			}
		}
		p.device = id
		p.actor = p.seated(seat)
		if seat != nil {
			welcome.Seat, welcome.Ring = seat.ID, seat.RingID
		}
		welcome.Device = &Identity{ID: id, Secret: secret}
	}
	// The connection is who it is from here, and is counted as the device's
	// only once it can be found as the device's.
	c.mu.Lock()
	c.is = p
	c.mu.Unlock()
	if p.device != "" {
		c.g.connected(p.device)
		if c.g.monitor != nil {
			c.g.monitor.Connected(p.device, in.Label)
		}
	}
	if p.display != "" && c.g.monitor != nil {
		c.g.monitor.DisplayConnected(p.display, c.remote)
	}
	welcome.Actor = &p.actor
	c.send(welcome)
	// Notices that waited for the device (19.7).
	if p.device != "" && c.g.monitor != nil {
		for _, n := range c.g.monitor.Pending(p.device) {
			c.send(Outbound{Type: MsgNoticeS, Notice: &n})
		}
	}
	c.g.tellReload(c, in.Version)
	if p.device != "" {
		c.g.refreshDevice(p.device)
	} else {
		c.g.refreshOrganizers()
	}
}

// tellReload tells a client that runs another version of the applications
// than this server serves to load them again (design §6.7): after the
// program was updated, the devices still hold the pages of the version
// before (1.9). Each device, or for the other applications each host, is
// told once per run of the server, so that a page that keeps arriving with
// the wrong version, from a cache the server does not control, is left to
// the health signal (19.2) instead of being reloaded for ever.
func (g *Server) tellReload(c *conn, version string) {
	if g.Version == "" || version == "" || version == g.Version {
		return
	}
	p := c.peer()
	key := "device/" + p.device
	if p.device == "" {
		key = p.actor.ID + "/" + c.remote
	}
	g.mu.Lock()
	told := g.reloadTold[key]
	if g.reloadTold == nil {
		g.reloadTold = map[string]bool{}
	}
	g.reloadTold[key] = true
	g.mu.Unlock()
	if told {
		return
	}
	c.send(Outbound{Type: MsgNoticeS, Notice: &health.Notice{Kind: "reload", Created: time.Now()}})
}

// identify resolves or issues a device identity. A device that arrives with
// an unknown id or a wrong secret is never taken for the device it names
// (4.6): it is registered as a new device, without a seat, and issued a fresh
// identity that replaces the one it held. That is the tablet last used at
// another competition served on this address; refusing it would lock it out,
// since the stale identity is sent again on every load, a seat code's
// included. It takes a seat as any new device does (4.7).
//
// Unknown is what the store says, never what a failed read leaves behind: a
// device whose identity could not be read is refused and says hello again,
// because issuing it a new identity would take its seat from it (4.8). The
// error returned is for the device to show and carries no internal detail
// (21.1); the cause is logged.
func (g *Server) identify(ctx context.Context, in Inbound) (id, newSecret string, err error) {
	if in.Device != nil && in.Device.ID != "" {
		known, err := readValue(ctx, g.store, func(tx *sql.Tx) (bool, error) {
			ok, err := domain.CheckDeviceSecret(tx, in.Device.ID, in.Device.Secret)
			if err != nil || !ok {
				return false, err
			}
			d, err := domain.GetDevice(tx, in.Device.ID)
			return d != nil, err
		})
		if err != nil {
			g.Logf("device %s: reading its identity: %v", in.Device.ID, err)
			return "", "", errUnreadable
		}
		if known {
			return in.Device.ID, "", nil
		}
		g.Logf("device identity %q is not known here; issuing a new one", in.Device.ID)
	}
	id, newSecret, err = g.register(ctx, in.Label)
	if err != nil {
		if _, refused := domain.IsRejection(err); !refused {
			g.Logf("registering a device: %v", err)
		}
		return "", "", fmt.Errorf("cannot register the device: %s", userMessage(err))
	}
	return id, newSecret, nil
}

// register registers a new device and issues its secret.
func (g *Server) register(ctx context.Context, label string) (id, secret string, err error) {
	reg := &domain.DeviceRegister{Label: label}
	// The request id must be unique even when two devices register within
	// one clock tick, so it is random rather than a timestamp.
	nonce, err := domain.NewDeviceSecret()
	if err != nil {
		return "", "", err
	}
	req := domain.Request{ID: "device.register/" + nonce, Actor: store.Actor{Kind: store.ActorDevice}}
	if _, err := g.model.Do(ctx, g.store, req, reg); err != nil {
		return "", "", err
	}
	if secret, err = domain.NewDeviceSecret(); err != nil {
		return "", "", err
	}
	if err := g.store.Aside(ctx, func(tx *sql.Tx) error { return domain.StoreDeviceSecret(tx, reg.ID, secret) }); err != nil {
		return "", "", err
	}
	return reg.ID, secret, nil
}

// errUnreadable is what a device is told when the server could not read what
// it holds about the device. It is temporary: the client connects again.
var errUnreadable = errors.New("the server could not read this device's record; connecting again")

func userMessage(err error) string {
	if r, ok := domain.IsRejection(err); ok {
		return r.Message
	}
	return "the server could not do it"
}

// seatOf returns the seat a device holds, or nil when it holds none. An
// error is a read that failed, which says nothing about the seat: a caller
// must not go on as if the device had none.
func (g *Server) seatOf(ctx context.Context, device string) (*domain.Seat, error) {
	return readValue(ctx, g.store, func(tx *sql.Tx) (*domain.Seat, error) {
		return domain.SeatOfDevice(tx, device)
	})
}

// headJudgeSeat returns a ring's head judge seat when a device holds it, or
// nil: where what the head judge must be told is sent.
func (g *Server) headJudgeSeat(ctx context.Context, ringID string) *domain.Seat {
	var head *domain.Seat
	g.store.Read(ctx, func(tx *sql.Tx) error {
		seats, _ := domain.ListSeats(tx, ringID)
		for i := range seats {
			if seats[i].Kind == domain.SeatHead && seats[i].Device != "" {
				head = &seats[i]
			}
		}
		return nil
	})
	return head
}

// connectionsOf returns the connections a device has open now.
func (g *Server) connectionsOf(device string) []*conn {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []*conn
	for c := range g.conns {
		if c.peer().device == device {
			out = append(out, c)
		}
	}
	return out
}

// actorNow resolves the connection's actor afresh: a device's seat may have
// changed since hello (4.4, 4.5, 4.9), so every command and view uses the
// seat the device holds now. When the seat cannot be read there is no actor
// to act as: a seated judge taken for a device without a seat would have
// their input refused for good, where the fault is the server's and passing.
func (c *conn) actorNow(ctx context.Context) (store.Actor, error) {
	p := c.peer()
	if p.organizer || p.device == "" {
		return p.actor, nil
	}
	seat, err := c.g.seatOf(ctx, p.device)
	if err != nil {
		return store.Actor{}, fmt.Errorf("reading the seat of device %s: %w", p.device, err)
	}
	return p.seated(seat), nil
}

func (c *conn) handleCommand(ctx context.Context, in Inbound) {
	if in.Kind == domain.KindCompetitionReset {
		// A reset is taken with the account's password (21.9), which no
		// command carries: a payload is kept in the log.
		c.send(Outbound{Type: MsgAnswer, Answer: &command.Answer{ID: in.ID, Code: command.CodePasswordNeeded, Field: "password",
			Message: "the competition is reset from the organizer application's Competition page, with the account's password"}})
		return
	}
	env := command.Envelope{ID: in.ID, Device: c.peer().device, Kind: in.Kind, Target: in.Target, Payload: in.Payload}
	var ans command.Answer
	var err error
	if env.Actor, err = c.actorNow(ctx); err != nil {
		// Nothing was done, and the answer says so: the same command sent
		// again is taken as new (16.6).
		ans = c.g.handler.Fail(env, err)
	} else {
		ans = c.g.handler.Handle(ctx, env)
	}
	if ans.Accepted && c.peer().organizer {
		c.g.settleOffice()
	}
	c.send(Outbound{Type: MsgAnswer, Answer: &ans})
}

// handleSubscribe records the views and sends each a snapshot.
func (c *conn) handleSubscribe(views []string) {
	c.mu.Lock()
	for _, v := range views {
		if _, ok := c.subs[v]; !ok {
			c.subs[v] = &subscription{}
		}
	}
	c.mu.Unlock()
	for _, v := range views {
		c.sendSnapshot(v)
	}
}

// errNoJudgeSeat refuses the judged view to whoever holds no judge's seat.
var errNoJudgeSeat = errors.New("only a judge's seat has earlier results")

// sendSnapshot sends a view in full with its next revision (16.2).
//
// A device is told nothing where it asks for the judged view without a judge's
// seat. It asks on connecting or waking for the views it had, and its seat may
// have changed since (4.5): its status view says so, and an error would stand on
// the screen of a judge or timekeeper who did nothing wrong.
func (c *conn) sendSnapshot(view string) {
	b, err := c.compute(view, nil)
	if errors.Is(err, errNoJudgeSeat) && c.peer().device != "" {
		return
	}
	if err != nil {
		c.fail(fmt.Sprintf("view %q: %s", view, err))
		return
	}
	c.deliver(view, b, true)
}

// deliver sends a build of a view with the view's next revision. Several
// commits refresh at once, and a build can be overtaken by a later one on its
// way here: one older than the newest the connection was offered is dropped,
// and uses no revision. One that says the same as what was last sent is not
// sent again, but counts as offered, so that nothing older follows it.
//
// A snapshot was asked for, and is always answered: when its build is the
// older one, with what the connection was last sent.
//
// The comparison, the revision and the place in the queue are one step under
// the connection's lock. Taken apart, two goroutines could queue their
// messages the other way round, and a client takes any snapshot for the state
// as it is (16.3).
func (c *conn) deliver(view string, b built, snapshot bool) {
	c.mu.Lock()
	sub := c.subs[view]
	if sub == nil {
		if !snapshot {
			c.mu.Unlock()
			return
		}
		sub = &subscription{}
		c.subs[view] = sub
	}
	if b.stamp.before(sub.stamp) {
		b = built{data: sub.last, stamp: sub.stamp}
	}
	sub.stamp = b.stamp
	if !snapshot && bytes.Equal(sub.last, b.data) {
		c.mu.Unlock()
		return
	}
	sub.revision++
	sub.last = b.data
	rev, device := sub.revision, c.is.device
	queued := c.queue(viewMessage(view, rev, snapshot, b.data))
	c.mu.Unlock()
	if !queued {
		c.tooSlow()
	}
	// Outside the lock: the monitor may be writing its history.
	if device != "" && c.g.monitor != nil {
		c.g.monitor.Sent(device, view, rev)
	}
}

// viewMessage is a view's message. The data is JSON already and goes in as it
// is: encoding it again would take some 5 ms for the organizer's results, for
// every connection and under its lock.
func viewMessage(view string, revision int, snapshot bool, data json.RawMessage) []byte {
	head, _ := json.Marshal(Outbound{Type: MsgView, View: view, Revision: revision, Snapshot: snapshot})
	b := make([]byte, 0, len(head)+len(data)+len(`,"data":`))
	b = append(b, head[:len(head)-1]...)
	b = append(b, `,"data":`...)
	b = append(b, data...)
	return append(b, '}')
}

// refresh recomputes the subscribed views and pushes those that changed with
// the next revision.
func (c *conn) refresh(cache *viewCache) {
	c.mu.Lock()
	views := make([]string, 0, len(c.subs))
	for v := range c.subs {
		views = append(views, v)
	}
	c.mu.Unlock()
	sort.Strings(views)
	// A judge's earlier results come after the ring, which is what the judge
	// waits for, and only for a change they can show.
	if i := slices.Index(views, ViewJudged); i >= 0 {
		views = slices.Delete(views, i, i+1)
		if !cache.passesJudged(c.peer().device) {
			views = append(views, ViewJudged)
		}
	}
	for _, v := range views {
		b, err := c.compute(v, cache)
		if err != nil {
			continue
		}
		c.deliver(v, b, false)
	}
}

// viewCache is what one refresh shares between the connections it goes
// through: the views it has built, each built once for the viewers that see
// it alike, and the seats devices hold, read once, where every connection's
// every view used to read its device's seat again in a transaction of its
// own. seats is nil when they could not be read; each connection then reads
// its own.
//
// rings is what the ring views of the refresh are made from, by ring: a
// ring's seats each have a view of their own, and all of them are made from
// one read of the ring (see domain.RingState). The judged views of its judges
// are made from another (domain.JudgedState). A nil cache keeps nothing.
//
// unjudged are the rings the refresh is for whose judged views the change
// cannot show in (see scope).
type viewCache struct {
	mu       sync.Mutex
	data     map[string]built
	seats    map[string]*domain.Seat // by the device holding the seat
	rings    map[string]ringRead
	unjudged map[string]bool
}

// ringRead is a ring as it was read at a state of the log: what its views are
// made from and what its judges' judged views are, each nil until it was read.
type ringRead struct {
	seq    int64
	state  *domain.RingState
	judged *domain.JudgedState
}

// passesJudged says whether the refresh leaves out the judged view of a device,
// because the change cannot show in its ring's. One whose seat could not be
// read is not left out.
func (cache *viewCache) passesJudged(device string) bool {
	if cache == nil {
		return false
	}
	seat := cache.seats[device]
	return seat != nil && cache.unjudged[seat.RingID]
}

// ringAt returns the ring as the refresh read it, when that was at the state
// of the log a build sees now; nil otherwise. A command can be committed
// between two builds of one refresh, and a view made from the earlier read
// would be stamped with the later state (16.2).
func (cache *viewCache) ringAt(ring string, seq int64) *domain.RingState {
	return cache.readAt(ring, seq).state
}

// judgedAt is ringAt for what the judged views of the ring are made from.
func (cache *viewCache) judgedAt(ring string, seq int64) *domain.JudgedState {
	return cache.readAt(ring, seq).judged
}

func (cache *viewCache) readAt(ring string, seq int64) ringRead {
	if cache == nil {
		return ringRead{}
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if r := cache.rings[ring]; r.seq == seq {
		return r
	}
	return ringRead{}
}

// keepRing keeps a ring as it was read at a state of the log, for the
// builds of the refresh that follow.
func (cache *viewCache) keepRing(ring string, seq int64, state *domain.RingState) {
	cache.keep(ring, seq, func(r *ringRead) { r.state = state })
}

// keepJudged is keepRing for what the judged views are made from.
func (cache *viewCache) keepJudged(ring string, seq int64, judged *domain.JudgedState) {
	cache.keep(ring, seq, func(r *ringRead) { r.judged = judged })
}

func (cache *viewCache) keep(ring string, seq int64, set func(*ringRead)) {
	if cache == nil {
		return
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.rings == nil {
		cache.rings = map[string]ringRead{}
	}
	r := cache.rings[ring]
	if r.seq != seq {
		r = ringRead{seq: seq}
	}
	set(&r)
	cache.rings[ring] = r
}

// newViewCache starts a refresh's cache with the seats held now.
func (g *Server) newViewCache() *viewCache {
	cache := &viewCache{data: map[string]built{}}
	held, err := readValue(context.Background(), g.store, func(tx *sql.Tx) ([]domain.Seat, error) { return domain.HeldSeats(tx) })
	if err != nil {
		g.Logf("refreshing views: reading the seats held: %v", err)
		return cache
	}
	cache.seats = make(map[string]*domain.Seat, len(held))
	for i := range held {
		cache.seats[held[i].Device] = &held[i]
	}
	return cache
}

// compute builds a view for this connection's viewer, and stamps it.
func (c *conn) compute(view string, cache *viewCache) (built, error) {
	ctx := context.Background()
	p := c.peer()
	organizer, display := p.organizer, p.display
	var actor store.Actor
	if cache != nil && cache.seats != nil {
		actor = p.seated(cache.seats[p.device])
	} else {
		var err error
		if actor, err = c.actorNow(ctx); err != nil {
			c.g.Logf("view %s: %v", view, err)
			return built{}, errors.New("the server could not read this device's seat")
		}
	}
	key := view + "|" + actor.Kind + "|" + actor.ID
	if view == ViewJoin {
		// The join screen's list is the same for whoever asks, so a refresh
		// builds it once for all the devices without a seat, where each had
		// its own: some sixty queries a tablet, on the commands' connection.
		key = view
	}
	if cache != nil {
		cache.mu.Lock()
		d, ok := cache.data[key]
		cache.mu.Unlock()
		if ok {
			return d, nil
		}
	}
	if view == ViewManage && !organizer {
		return built{}, errors.New("the management view is the organizer's")
	}
	if k, build := c.g.keptView(view, organizer); k != nil {
		return k.get(ctx, c.g, store.Office, build)
	}
	read := c.g.store.Read
	if p.office() {
		read = func(ctx context.Context, fn func(tx *sql.Tx) error) error {
			return c.g.store.View(ctx, store.Office, fn)
		}
	}
	var b built
	err := read(ctx, func(tx *sql.Tx) error {
		var v any
		var err error
		if b, err = c.g.stamped(tx); err != nil {
			return err
		}
		switch {
		case view == ViewJoin:
			v, err = domain.GetJoinInfo(tx, c.g.model.Rulesets())
		case view == ViewMe:
			if p.device == "" {
				return errors.New("only a device has a status view")
			}
			c.mu.Lock()
			replaced := c.replaced
			c.mu.Unlock()
			var me *MeView
			if me, err = c.g.meView(tx, p.device, replaced); err == nil && replaced && me.Seat != nil {
				// The organizer gave the device a seat again (4.5). The flag was
				// read inside this read, so the seat is later than the loss.
				me.Replaced = false
				c.mu.Lock()
				c.replaced = false
				c.mu.Unlock()
			}
			v = me
		case view == ViewOps:
			if !organizer {
				return errors.New("the operations view is the organizer's")
			}
			v, err = c.g.opsView(tx)
		case strings.HasPrefix(view, ViewDisplay+":"):
			v, err = c.g.model.BuildDisplayView(tx, strings.TrimPrefix(view, ViewDisplay+":"))
		case view == ViewRing || strings.HasPrefix(view, ViewRing+":"):
			ring := strings.TrimPrefix(strings.TrimPrefix(view, ViewRing), ":")
			viewer := domain.Viewer{Organizer: organizer}
			if actor.Kind == store.ActorSeat {
				if viewer.Seat, err = domain.GetSeat(tx, actor.ID); err != nil {
					return err
				}
				// The actor was resolved before this transaction began. A
				// seat handed to another device since is no longer this
				// device's to see; the handover's own refresh follows.
				if viewer.Seat != nil && viewer.Seat.Device != p.device {
					viewer.Seat = nil
				}
				if viewer.Seat != nil && ring == "" {
					ring = viewer.Seat.RingID
				}
			}
			if ring == "" && display != "" {
				ring = display
			}
			if ring == "" {
				return errors.New("the device holds no seat; subscribe to join instead")
			}
			if !organizer && (viewer.Seat == nil || viewer.Seat.RingID != ring) {
				return errors.New("this device may only see its own ring")
			}
			v, err = c.g.ringView(tx, ring, viewer, b.stamp.seq, cache)
		case view == ViewJudged:
			// A judge's own, of the ring the seat is in, and nobody else's.
			var seat *domain.Seat
			if actor.Kind == store.ActorSeat {
				if seat, err = domain.GetSeat(tx, actor.ID); err != nil {
					return err
				}
			}
			// As for the ring: the seat may be another device's by now.
			if seat == nil || seat.Kind != domain.SeatJudge || seat.Device != p.device {
				return errNoJudgeSeat
			}
			v, err = c.g.judgedView(tx, seat, b.stamp.seq, cache)
		default:
			return fmt.Errorf("unknown view")
		}
		if err != nil {
			return err
		}
		b.data, err = json.Marshal(v)
		return err
	})
	if err != nil {
		return built{}, err
	}
	if cache != nil {
		cache.mu.Lock()
		cache.data[key] = b
		cache.mu.Unlock()
	}
	return b, nil
}

// stamped begins a build in its read: it returns the build's stamp with no
// data yet. It must be the first thing that is read. SQLite settles what a
// transaction sees at its first read, so the number is that of the state the
// view is built from; and what the view takes from outside the store it reads
// after its place among the builds is given, so a later build has it as new.
func (g *Server) stamped(tx *sql.Tx) (b built, err error) {
	if b.stamp.seq, err = revision(tx); err != nil {
		return built{}, err
	}
	b.stamp.build = g.builds.Add(1)
	return b, nil
}

// meView builds a device's own status view.
func (g *Server) meView(tx *sql.Tx, device string, replaced bool) (*MeView, error) {
	v := &MeView{Device: device, Replaced: replaced}
	if d, _ := domain.GetDevice(tx, device); d != nil {
		v.Label, v.Language = d.Label, d.Language
		if d.Standby {
			v.Standby = d.RingID
		}
	}
	seat, err := domain.SeatOfDevice(tx, device)
	if err != nil {
		return nil, err
	}
	if seat != nil {
		v.Seat = seat
		if r, _ := domain.GetRing(tx, seat.RingID); r != nil {
			v.RingName = r.Name
		}
	}
	return v, nil
}

// ringView makes a viewer's view of the ring, from what the refresh has read
// of it when that is the state this read sees (seq), and adds what the store
// does not hold: connection state on its seats (11.10), for the head judge
// and organizer the ring's pending auto-advance (5.12), the asks to reopen
// that stand (7.11), and for a judge whether the whole panel was reopened
// (7.14).
func (g *Server) ringView(tx *sql.Tx, ring string, viewer domain.Viewer, seq int64, cache *viewCache) (*domain.RingView, error) {
	state := cache.ringAt(ring, seq)
	if state == nil {
		var err error
		if state, err = g.model.ReadRing(tx, ring); err != nil {
			return nil, err
		}
		cache.keepRing(ring, seq, state)
	}
	v := state.View(viewer)
	for i := range v.Seats {
		v.Seats[i].Connected = v.Seats[i].Device != "" && g.IsConnected(v.Seats[i].Device)
	}
	if viewer.Organizer || (viewer.Seat != nil && viewer.Seat.Kind == domain.SeatHead) {
		v.Advance = g.pendingAdvance(v)
	}
	g.fillAsks(v, viewer)
	g.fillReopens(v)
	return v, nil
}

// judgedView makes a judge's view of the earlier results (7.12), from what the
// refresh has read of the ring's when that is the state this read sees (seq).
func (g *Server) judgedView(tx *sql.Tx, seat *domain.Seat, seq int64, cache *viewCache) (*domain.JudgedView, error) {
	state := cache.judgedAt(seat.RingID, seq)
	if state == nil {
		var err error
		if state, err = g.model.ReadJudged(tx, seat.RingID); err != nil {
			return nil, err
		}
		cache.keepJudged(seat.RingID, seq, state)
	}
	return state.View(seat), nil
}

// pendingAdvance returns the ring's armed auto-advance when it will in fact
// move the ring: the ring is still on the entry the advance was armed from,
// every current routine is still published (a reopen leaves the timer armed
// and makes its move a refused one), and an entry is left to call. This is
// checked against the view's own state, so that a view built for the head
// judge's own move, before the ring runtime has dropped the advance that
// move pre-empts, does not show it.
func (g *Server) pendingAdvance(v *domain.RingView) *domain.ViewAdvance {
	if g.Advance == nil || !v.HasNext || len(v.Current) == 0 {
		return nil
	}
	from, due, ok := g.Advance(v.Ring.ID)
	if !ok || from != v.Cursor.EntryID {
		return nil
	}
	for _, r := range v.Current {
		if r.State != domain.RoutinePublished {
			return nil
		}
	}
	return &domain.ViewAdvance{At: due}
}

// opsPayload is the operations view with the monitor's health and alerts,
// and the relays (25.14).
type opsPayload struct {
	*domain.OpsView
	Health []health.Status `json:"health"`
	Alerts []health.Alert  `json:"alerts"`
	Paused bool            `json:"paused"`
	Relays []RelayStatus   `json:"relays"`
}

func (g *Server) opsView(tx *sql.Tx) (*opsPayload, error) {
	v, err := g.model.BuildOpsView(tx)
	if err != nil {
		return nil, err
	}
	for i := range v.Rings {
		for j := range v.Rings[i].Seats {
			s := &v.Rings[i].Seats[j]
			s.Connected = s.Device != "" && g.IsConnected(s.Device)
		}
	}
	p := &opsPayload{OpsView: v}
	if g.monitor != nil {
		p.Health, p.Alerts, p.Paused = g.monitor.All(), g.monitor.Alerts(), g.monitor.Paused()
	}
	p.Relays, _ = g.Relays(tx)
	if p.Relays == nil {
		p.Relays = []RelayStatus{}
	}
	return p, nil
}

// handleHeartbeat answers with a clock sample and feeds the monitor (§6.4,
// §6.5). The round trip the monitor records is the WebSocket ping the
// server measures itself; the client's figures ride along.
func (c *conn) handleHeartbeat(in Inbound) {
	now := c.g.store.Now()
	c.send(Outbound{Type: MsgClock, T: in.T, Server: serverTime(now)})
	p := c.peer()
	if (p.device == "" && p.display == "") || c.g.monitor == nil {
		return
	}
	var f health.Figures
	if in.Figures != nil {
		f = *in.Figures
	}
	// The ping needs the read loop free to take the pong, so the measurement
	// runs beside it.
	go func() {
		rtt := c.measureRTT()
		if p.display != "" {
			c.g.monitor.DisplayHeartbeat(p.display, c.remote, rtt, f)
			return
		}
		c.g.monitor.Heartbeat(p.device, rtt, f)
	}()
}

// measureRTT pings the client over the WebSocket and times the pong.
func (c *conn) measureRTT() time.Duration {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	if err := c.ws.Ping(ctx); err != nil {
		return 5 * time.Second
	}
	return time.Since(start)
}

// handleNotice delivers an organizer's notice to a device (19.7), records a
// device's ready answer (19.13) or takes a judge's ask to reopen (7.11).
func (c *conn) handleNotice(ctx context.Context, in Inbound) {
	p := c.peer()
	organizer, device := p.organizer, p.device
	// An ask needs no monitor: it is kept by the gateway and shown in the view.
	if device != "" && in.Kind == "reopen-ask" {
		c.g.askReopen(ctx, device, in.Text)
		return
	}
	if c.g.monitor == nil {
		return
	}
	switch {
	case organizer:
		switch in.Kind {
		case "identify", "message", "reload", "ready":
		default:
			c.fail("notice kinds are identify, message, reload and ready")
			return
		}
		n := c.g.monitor.Notify(in.To, in.Kind, in.Text)
		c.g.deliver(in.To, n)
	case device != "" && in.Kind == "ready":
		c.g.monitor.ReadyAnswer(device)
		c.g.refreshOrganizers()
	case device != "" && in.Kind == "rejected":
		// A queued input rejected on resend is raised to the ring's head
		// judge as well as shown to the sender (16.8).
		seat, err := c.g.seatOf(ctx, device)
		if err != nil {
			c.g.Logf("device %s: reading its seat for a rejected input's notice: %v", device, err)
		}
		if seat == nil {
			return
		}
		if head := c.g.headJudgeSeat(ctx, seat.RingID); head != nil && head.Device != device {
			n := c.g.monitor.Notify(head.Device, "message", fmt.Sprintf("%s: a queued input was rejected on reconnecting: %s", seat.Label(), in.Text))
			c.g.deliver(head.Device, n)
		}
	default:
		// That includes the Ready? request, which is the organizer's (19.13).
		c.fail("only the organizer sends notices")
	}
}

// replaced tells a connection its device lost its seat to another device
// (4.9, 4.10): the one blocking screen a judge ever sees (20.8). Any inputs
// it still has queued are reported rather than applied, since its actor is
// now a bare device.
func (c *conn) markReplaced() {
	c.mu.Lock()
	c.replaced = true
	c.mu.Unlock()
	c.send(Outbound{Type: MsgNoticeS, Notice: &health.Notice{Kind: "replaced", Text: "This device was replaced in its seat.", Created: time.Now()}})
}

// deliver pushes a notice to a device's live connections and marks it
// delivered; the monitor keeps it for a device that is away, which gets it
// at its next hello (19.7). ReadyRequest sends it to a ring.
func (g *Server) deliver(device string, n health.Notice) {
	conns := g.connectionsOf(device)
	if len(conns) == 0 {
		return
	}
	g.monitor.Delivered(n.ID)
	for _, c := range conns {
		c.send(Outbound{Type: MsgNoticeS, Notice: &n})
	}
}

// ReadyRequest asks every seated device of a ring to confirm it is ready
// (19.13).
func (g *Server) ReadyRequest(ctx context.Context, ringID string) error {
	if g.monitor == nil {
		return nil
	}
	seats, err := readValue(ctx, g.store, func(tx *sql.Tx) ([]domain.Seat, error) {
		return domain.ListSeats(tx, ringID)
	})
	if err != nil {
		return err
	}
	for _, s := range seats {
		if s.Device != "" {
			n := g.monitor.Notify(s.Device, "ready", "Ready?")
			g.deliver(s.Device, n)
		}
	}
	return nil
}
