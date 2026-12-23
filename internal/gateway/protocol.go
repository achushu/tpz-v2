// Package gateway is the sync gateway (design §2.7, §6): it terminates client
// connections over WebSocket with JSON messages (stack.md S4), authenticates
// the device or organizer session, accepts commands and answers each once,
// pushes revisioned views in order through one writer per connection,
// answers snapshot requests, serves clock samples and heartbeats, and keeps
// every connection's faults to itself (16.11). It holds no competition state.
package gateway

import (
	"encoding/json"

	"tpz/internal/command"
	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/store"
)

// Message types, client to server.
const (
	MsgHello     = "hello"     // first message: identity or session
	MsgCommand   = "command"   // a command (design §6.1)
	MsgSubscribe = "subscribe" // views to receive
	MsgSnapshot  = "snapshot"  // request a full snapshot of a view (16.2)
	MsgHeartbeat = "heartbeat" // clock sample request with health figures (§6.4, §6.5)
	MsgAck       = "ack"       // a view revision was applied
	MsgNotice    = "notice"    // organizer: send a device a notice (19.7); device: ready answer
)

// Message types, server to client.
const (
	MsgWelcome = "welcome" // answer to hello
	MsgAnswer  = "answer"  // answer to a command
	MsgView    = "view"    // a view snapshot or update
	MsgClock   = "clock"   // answer to a heartbeat
	MsgError   = "error"   // this connection sent something unusable
	MsgNoticeS = "notice"  // a notice for the device (§6.7)
)

// Views a client may subscribe to.
const (
	ViewRing    = "ring"    // the seat's ring, filtered by entitlement
	ViewJudged  = "judged"  // a judge's own scores beside the event's published results (7.12)
	ViewDisplay = "display" // a ring's display: "display:<ring id>"
	ViewOps     = "ops"     // the operations view (organizer)
	ViewJoin    = "join"    // rings and seats for the join screen
	ViewMe      = "me"      // a device's own status: seat, ring, standby
	ViewManage  = "manage"  // the organizer's management boards
	ViewResults = "results" // event and all-around standings (organizer; anyone when public, 15.7)
	ViewVenue   = "venue"   // the venue-wide display (14.7)
)

// MeView is a device's own status (4.8, 4.10, 20.10): what seat it holds
// now, so that the application renders for it without any action on the
// device, and whether it is standing by for a ring.
type MeView struct {
	Device   string       `json:"device"`
	Label    string       `json:"label,omitempty"`
	Language string       `json:"language,omitempty"`
	Seat     *domain.Seat `json:"seat,omitempty"`
	RingName string       `json:"ring_name,omitempty"`
	Standby  string       `json:"standby,omitempty"` // ring id when standing by
	// Replaced is set when this device was replaced in a seat it held
	// during this connection (4.9, 4.10).
	Replaced bool `json:"replaced,omitempty"`
}

// Inbound is any message from a client; Type selects which fields apply.
type Inbound struct {
	Type string `json:"type"`

	// hello
	Device  *Identity `json:"device,omitempty"`  // nil for a new device or an organizer
	Session string    `json:"session,omitempty"` // organizer session token
	Label   string    `json:"label,omitempty"`
	Display string    `json:"display,omitempty"` // a display connects for a ring, no identity needed
	Public  bool      `json:"public,omitempty"`  // the public results application, no identity (15.7)
	Version string    `json:"version,omitempty"` // application version

	// command
	ID      string          `json:"id,omitempty"`
	Kind    string          `json:"kind,omitempty"`
	Target  string          `json:"target,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`

	// subscribe / snapshot / ack
	Views    []string `json:"views,omitempty"`
	View     string   `json:"view,omitempty"`
	Revision int      `json:"revision,omitempty"`

	// heartbeat: the client's monotonic reading at send, echoed back, and
	// its figures
	T       int64           `json:"t,omitempty"`
	Figures *health.Figures `json:"figures,omitempty"`

	// notice from the organizer to a device, or a device's ready answer
	To   string `json:"to,omitempty"`
	Text string `json:"text,omitempty"`
}

// Identity is a device's stable identity (4.6).
type Identity struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

// Outbound is any message to a client.
type Outbound struct {
	Type string `json:"type"`

	// welcome
	Device *Identity    `json:"device,omitempty"`
	Actor  *store.Actor `json:"actor,omitempty"`
	Seat   string       `json:"seat,omitempty"`
	Ring   string       `json:"ring,omitempty"`
	Server *ServerTime  `json:"server,omitempty"`
	Run    string       `json:"run,omitempty"`

	// answer
	Answer *command.Answer `json:"answer,omitempty"`

	// view
	View     string          `json:"view,omitempty"`
	Revision int             `json:"revision,omitempty"`
	Snapshot bool            `json:"snapshot,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`

	// clock
	T int64 `json:"t,omitempty"`

	// error
	Message string `json:"message,omitempty"`

	// notice
	Notice *health.Notice `json:"notice,omitempty"`
}

// ServerTime is the server's stamp as sent to clients: run, monotonic
// nanoseconds and wall-clock time (design §6.4).
type ServerTime struct {
	Run  string `json:"run"`
	Mono int64  `json:"mono"`
	Wall string `json:"wall"`
}

func serverTime(st store.Stamp) *ServerTime {
	return &ServerTime{Run: st.Run, Mono: int64(st.Mono), Wall: st.Wall.UTC().Format("2006-01-02T15:04:05.000000000Z07:00")}
}
