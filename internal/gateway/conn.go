package gateway

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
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

	mu        sync.Mutex
	actor     store.Actor
	device    string // device id, "" for an organizer or display
	organizer bool
	display   string // ring id when a display
	public    bool   // the public results application (15.7)
	hello     bool
	subs      map[string]*subscription
	closed    bool
	// replaced is set when another device took this device's seat (4.9).
	replaced bool
	// remote is the host the connection came from.
	remote string
}

type subscription struct {
	revision int
	last     json.RawMessage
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
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return
	}
	select {
	case c.out <- b:
	default:
		c.g.Logf("connection %s/%s too slow; closing", c.actor.Kind, c.actor.ID)
		c.ws.Close(websocket.StatusTryAgainLater, "too slow")
	}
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
	wasHello, device := c.hello, c.device
	c.closed = true
	c.mu.Unlock()
	if wasHello && device != "" {
		c.g.disconnected(device)
		if c.g.monitor != nil {
			c.g.monitor.Disconnected(device)
		}
		c.g.refreshDevice(device)
	}
}

// handle processes one message. A panic or an unusable message is reported
// to this connection only (16.11).
func (c *conn) handle(ctx context.Context, data []byte) {
	defer func() {
		if r := recover(); r != nil {
			c.g.Logf("connection %s/%s: panic handling a message: %v; %s", c.actor.Kind, c.actor.ID, r, debug.Stack())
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
	c.mu.Lock()
	hello := c.hello
	c.mu.Unlock()
	if !hello && in.Type != MsgHello {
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
	c.mu.Lock()
	if c.hello {
		c.mu.Unlock()
		c.fail("hello was already said")
		return
	}
	c.mu.Unlock()
	welcome := Outbound{Type: MsgWelcome, Server: serverTime(c.g.store.Now()), Run: c.g.store.Now().Run}
	switch {
	case in.Session != "":
		sess, err := asideValue(ctx, c.g.store, func(tx *sql.Tx) (*auth.Session, error) {
			return auth.Authenticate(tx, in.Session, time.Now())
		})
		if err != nil {
			c.refuse("the session is not signed in")
			return
		}
		c.mu.Lock()
		c.actor, c.organizer, c.hello = store.Actor{Kind: store.ActorUser, ID: sess.User}, true, true
		c.mu.Unlock()
	case in.Display != "":
		c.mu.Lock()
		c.display, c.actor, c.hello = in.Display, store.Actor{Kind: store.ActorDevice, ID: "display"}, true
		c.mu.Unlock()
		welcome.Ring = in.Display
	case in.Public:
		c.mu.Lock()
		c.public, c.actor, c.hello = true, store.Actor{Kind: store.ActorDevice, ID: "public"}, true
		c.mu.Unlock()
	default:
		id, secret, err := c.g.identify(ctx, in)
		if err != nil {
			c.refuse(err.Error())
			return
		}
		seat := c.g.seatOf(ctx, id)
		c.mu.Lock()
		c.device, c.hello = id, true
		if seat != nil {
			c.actor = store.Actor{Kind: store.ActorSeat, ID: seat.ID}
			welcome.Seat, welcome.Ring = seat.ID, seat.RingID
		} else {
			c.actor = store.Actor{Kind: store.ActorDevice, ID: id}
		}
		c.mu.Unlock()
		if secret != "" {
			welcome.Device = &Identity{ID: id, Secret: secret}
		} else {
			welcome.Device = &Identity{ID: id}
		}
		c.g.connected(id)
		if c.g.monitor != nil {
			c.g.monitor.Connected(id, in.Label)
		}
	}
	a := c.actor
	welcome.Actor = &a
	c.send(welcome)
	// Notices that waited for the device (19.7).
	if c.device != "" && c.g.monitor != nil {
		for _, n := range c.g.monitor.Pending(c.device) {
			n := n
			c.send(Outbound{Type: MsgNoticeS, Notice: &n})
		}
	}
	c.g.tellReload(c, in.Version)
	if c.device != "" {
		c.g.refreshDevice(c.device)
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
	key := "device/" + c.device
	if c.device == "" {
		key = c.actor.ID + "/" + c.remote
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
func (g *Server) identify(ctx context.Context, in Inbound) (id, newSecret string, err error) {
	if in.Device != nil && in.Device.ID != "" {
		var ok bool
		var known *domain.Device
		g.store.Read(ctx, func(tx *sql.Tx) error {
			ok, _ = domain.CheckDeviceSecret(tx, in.Device.ID, in.Device.Secret)
			known, _ = domain.GetDevice(tx, in.Device.ID)
			return nil
		})
		if ok && known != nil {
			return in.Device.ID, "", nil
		}
		g.Logf("device identity %q is not known here; issuing a new one", in.Device.ID)
	}
	// A new device: register it and issue a secret.
	reg := &domain.DeviceRegister{Label: in.Label}
	// The request id must be unique even when two devices register within
	// one clock tick, so it is random rather than a timestamp.
	nonce, err := domain.NewDeviceSecret()
	if err != nil {
		return "", "", err
	}
	req := domain.Request{ID: "device.register/" + nonce, Actor: store.Actor{Kind: store.ActorDevice}}
	if _, err := g.model.Do(ctx, g.store, req, reg); err != nil {
		return "", "", fmt.Errorf("cannot register the device: %v", userMessage(err))
	}
	secret, err := domain.NewDeviceSecret()
	if err != nil {
		return "", "", err
	}
	if err := g.store.Aside(ctx, func(tx *sql.Tx) error { return domain.StoreDeviceSecret(tx, reg.ID, secret) }); err != nil {
		return "", "", err
	}
	return reg.ID, secret, nil
}

func userMessage(err error) string {
	if r, ok := domain.IsRejection(err); ok {
		return r.Message
	}
	return "the server could not do it"
}

func (g *Server) seatOf(ctx context.Context, device string) *domain.Seat {
	var seat *domain.Seat
	g.store.Read(ctx, func(tx *sql.Tx) error {
		seat, _ = domain.SeatOfDevice(tx, device)
		return nil
	})
	return seat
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
		if c.device == device {
			out = append(out, c)
		}
	}
	return out
}

// actorNow resolves the connection's actor afresh: a device's seat may have
// changed since hello (4.4, 4.5, 4.9), so every command and view uses the
// seat the device holds now.
func (c *conn) actorNow(ctx context.Context) store.Actor {
	c.mu.Lock()
	device, organizer := c.device, c.organizer
	actor := c.actor
	c.mu.Unlock()
	if organizer || device == "" {
		return actor
	}
	if seat := c.g.seatOf(ctx, device); seat != nil {
		return store.Actor{Kind: store.ActorSeat, ID: seat.ID}
	}
	return store.Actor{Kind: store.ActorDevice, ID: device}
}

func (c *conn) handleCommand(ctx context.Context, in Inbound) {
	actor := c.actorNow(ctx)
	ans := c.g.handler.Handle(ctx, command.Envelope{ID: in.ID, Device: c.device, Actor: actor, Kind: in.Kind, Target: in.Target, Payload: in.Payload})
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

// sendSnapshot sends a view in full with its next revision (16.2).
func (c *conn) sendSnapshot(view string) {
	data, err := c.compute(view, nil)
	if err != nil {
		c.fail(fmt.Sprintf("view %q: %s", view, err))
		return
	}
	c.mu.Lock()
	sub := c.subs[view]
	if sub == nil {
		sub = &subscription{}
		c.subs[view] = sub
	}
	sub.revision++
	sub.last = data
	rev := sub.revision
	c.mu.Unlock()
	c.send(Outbound{Type: MsgView, View: view, Revision: rev, Snapshot: true, Data: data})
	c.noteSent(view, rev)
}

func (c *conn) noteSent(view string, rev int) {
	if c.device != "" && c.g.monitor != nil {
		c.g.monitor.Sent(c.device, view, rev)
	}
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
	for _, v := range views {
		data, err := c.compute(v, cache)
		if err != nil {
			continue
		}
		c.mu.Lock()
		sub := c.subs[v]
		if sub == nil || bytes.Equal(sub.last, data) {
			c.mu.Unlock()
			continue
		}
		sub.revision++
		sub.last = data
		rev := sub.revision
		c.mu.Unlock()
		c.send(Outbound{Type: MsgView, View: v, Revision: rev, Data: data})
		c.noteSent(v, rev)
	}
}

// viewCache shares view computations within one refresh.
type viewCache struct {
	mu   sync.Mutex
	data map[string]json.RawMessage
}

// compute builds a view for this connection's viewer.
func (c *conn) compute(view string, cache *viewCache) (json.RawMessage, error) {
	ctx := context.Background()
	actor := c.actorNow(ctx)
	c.mu.Lock()
	organizer, display := c.organizer, c.display
	c.mu.Unlock()
	key := view + "|" + actor.Kind + "|" + actor.ID
	if cache != nil {
		cache.mu.Lock()
		d, ok := cache.data[key]
		cache.mu.Unlock()
		if ok {
			return d, nil
		}
	}
	var data []byte
	err := c.g.store.Read(ctx, func(tx *sql.Tx) error {
		var v any
		var err error
		switch {
		case view == ViewJoin:
			v, err = domain.GetJoinInfo(tx, c.g.model.Rulesets())
		case view == ViewMe:
			c.mu.Lock()
			device, replaced := c.device, c.replaced
			c.mu.Unlock()
			if device == "" {
				return errors.New("only a device has a status view")
			}
			v, err = c.g.meView(tx, device, replaced)
		case view == ViewOps:
			if !organizer {
				return errors.New("the operations view is the organizer's")
			}
			v, err = c.g.opsView(tx)
		case view == ViewManage:
			if !organizer {
				return errors.New("the management view is the organizer's")
			}
			v, err = c.g.model.BuildManageView(tx)
		case view == ViewResults:
			// The organizer's copy, or the public copy, empty until the
			// organizer makes results public (15.7); it fills in live.
			v, err = c.g.model.BuildResultsView(tx, domain.ResultsOptions{Organizer: organizer, Public: c.g.resultsPublic(tx)})
		case view == ViewVenue || view == ViewDisplay+":venue":
			v, err = c.g.model.BuildVenueView(tx)
		case strings.HasPrefix(view, ViewDisplay+":"):
			v, err = c.g.model.BuildDisplayView(tx, strings.TrimPrefix(view, ViewDisplay+":"))
		case view == ViewRing || strings.HasPrefix(view, ViewRing+":"):
			ring := strings.TrimPrefix(strings.TrimPrefix(view, ViewRing), ":")
			viewer := domain.Viewer{Organizer: organizer}
			if actor.Kind == store.ActorSeat {
				viewer.Seat, _ = domain.GetSeat(tx, actor.ID)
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
			v, err = c.g.ringView(tx, ring, viewer)
		default:
			return fmt.Errorf("unknown view")
		}
		if err != nil {
			return err
		}
		data, err = json.Marshal(v)
		return err
	})
	if err != nil {
		return nil, err
	}
	if cache != nil {
		cache.mu.Lock()
		cache.data[key] = data
		cache.mu.Unlock()
	}
	return data, nil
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

// ringView adds what the store does not hold to the ring view: connection
// state on its seats (11.10) and, for the head judge and organizer, the
// ring's pending auto-advance (5.12).
func (g *Server) ringView(tx *sql.Tx, ring string, viewer domain.Viewer) (*domain.RingView, error) {
	v, err := g.model.BuildRingView(tx, ring, viewer)
	if err != nil {
		return nil, err
	}
	for i := range v.Seats {
		v.Seats[i].Connected = v.Seats[i].Device != "" && g.IsConnected(v.Seats[i].Device)
	}
	if viewer.Organizer || (viewer.Seat != nil && viewer.Seat.Kind == domain.SeatHead) {
		v.Advance = g.pendingAdvance(v)
	}
	return v, nil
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
	if c.device == "" || c.g.monitor == nil {
		return
	}
	var f health.Figures
	if in.Figures != nil {
		f = *in.Figures
	}
	// The ping needs the read loop free to take the pong, so the measurement
	// runs beside it.
	device := c.device
	go func() {
		rtt := c.measureRTT()
		c.g.monitor.Heartbeat(device, rtt, f)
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

// handleNotice delivers an organizer's notice to a device (19.7) or records
// a device's ready answer (19.13).
func (c *conn) handleNotice(ctx context.Context, in Inbound) {
	if c.g.monitor == nil {
		return
	}
	c.mu.Lock()
	organizer, device := c.organizer, c.device
	c.mu.Unlock()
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
		seat := c.g.seatOf(ctx, device)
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

// deliver pushes a notice to a device's live connections; the monitor keeps
// it for a device that is away. ReadyRequest sends it to a ring.
func (g *Server) deliver(device string, n health.Notice) {
	for _, c := range g.connectionsOf(device) {
		c.g.monitor.Pending(device) // marks delivered
		nn := n
		c.send(Outbound{Type: MsgNoticeS, Notice: &nn})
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
