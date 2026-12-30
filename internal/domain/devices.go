package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"tpz/internal/store"
)

// Device is a client device known to the competition (design §3, 4.6). Its
// identity is a random id plus a secret the device alone holds; the server
// keeps the secret's hash aside from the log (21.6). A device belongs to a
// ring as a seated device (through a seat) or as a standby device (4.10).
type Device struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	RingID   string `json:"ring,omitempty"`
	Standby  bool   `json:"standby,omitempty"`
	Language string `json:"language,omitempty"`
}

// Settings keys this file reads.
const (
	// SettingJoinCode is the code a device must give to take a seat (4.14);
	// "" means none is required.
	SettingJoinCode = "join_code"
	// SettingHeadJudgeAbandonSeconds is how long the head judge seat's
	// device must have been disconnected before another device may take the
	// seat (4.9).
	SettingHeadJudgeAbandonSeconds = "head_judge_abandon_seconds"
	DefaultHeadJudgeAbandon        = 120 * time.Second
)

// JoinCodeOf reads the code a device must give to take a seat (4.14) from
// the competition's settings; "" means none is required.
func JoinCodeOf(s Settings) string {
	code, _ := s[SettingJoinCode].(string)
	return code
}

// DeviceOffline reports how long a device has been disconnected, and whether
// the gateway knows the device at all. The gateway's presence tracker
// replaces it (task 23); until then no device is known to be offline, which
// keeps a held head judge seat safe.
var DeviceOffline = func(device string) (offlineFor time.Duration, known bool) { return 0, false }

const deviceColumns = "id, label, ring_id, standby, language"

func scanDevice(r scanner) (Device, error) {
	var d Device
	err := r.Scan(&d.ID, &d.Label, &d.RingID, &d.Standby, &d.Language)
	return d, err
}

// GetDevice returns a device by id, or nil.
func GetDevice(q DB, id string) (*Device, error) {
	d, err := scanDevice(q.QueryRow("SELECT "+deviceColumns+" FROM devices WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

// ListDevices returns every device, by label then id.
func ListDevices(q DB) ([]Device, error) {
	return queryAll(q, scanDevice, "SELECT "+deviceColumns+" FROM devices ORDER BY label, id")
}

// StandbyDevices returns a ring's standby devices.
func StandbyDevices(q DB, ringID string) ([]Device, error) {
	return queryAll(q, scanDevice, "SELECT "+deviceColumns+" FROM devices WHERE ring_id=? AND standby=1 ORDER BY label, id", ringID)
}

// ---- identity secrets (aside) ----

// NewDeviceSecret makes the secret a device will hold.
func NewDeviceSecret() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func secretHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// StoreDeviceSecret records a device's secret hash, aside from the log.
func StoreDeviceSecret(tx *sql.Tx, deviceID, secret string) error {
	return exec(tx, "INSERT INTO device_secrets(device_id, hash) VALUES (?, ?) ON CONFLICT(device_id) DO UPDATE SET hash=excluded.hash", deviceID, secretHash(secret))
}

// CheckDeviceSecret reports whether a device presented its own secret.
func CheckDeviceSecret(q DB, deviceID, secret string) (bool, error) {
	var h string
	err := q.QueryRow("SELECT hash FROM device_secrets WHERE device_id=?", deviceID).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return h == secretHash(secret), nil
}

// ---- join information ----

// JoinSeat is a seat as the join screen lists it.
type JoinSeat struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Held  bool   `json:"held"`
	// Position is a judge seat's panel position ("A1", or "standby") under
	// the layout for the event the ring is running or will start with, so
	// that a judge choosing a seat sees where it sits on the panel (4.7).
	// Empty for other seats and for a ring with no event to run.
	Position string `json:"position,omitempty"`
}

// JoinRing is a ring as the join screen lists it.
type JoinRing struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Seats []JoinSeat `json:"seats"`
}

// JoinInfo is what a device needs to take a seat in the fewest steps (4.7):
// the rings, their seats with their panel positions, and whether a join code
// is required. It carries the competition's theme (20.6) for the screens
// shown before any seat is taken.
type JoinInfo struct {
	Competition      string     `json:"competition"`
	Theme            string     `json:"theme,omitempty"`
	JoinCodeRequired bool       `json:"join_code_required"`
	Rings            []JoinRing `json:"rings"`
}

// GetJoinInfo builds the join screen's data.
func GetJoinInfo(q DB, rulesets *Rulesets) (*JoinInfo, error) {
	info := &JoinInfo{Rings: []JoinRing{}}
	comp, err := GetCompetition(q)
	if err != nil {
		return nil, err
	}
	if comp != nil {
		info.Competition, info.Theme = comp.Name, comp.Theme
		info.JoinCodeRequired = JoinCodeOf(comp.Settings) != ""
	}
	rings, err := ListRings(q)
	if err != nil {
		return nil, err
	}
	for _, r := range rings {
		if r.Status != StatusActive {
			continue
		}
		jr := JoinRing{ID: r.ID, Name: r.Name, Seats: []JoinSeat{}}
		seats, err := ListSeats(q, r.ID)
		if err != nil {
			return nil, err
		}
		// A layout that cannot be read costs the positions, never the seats.
		layout, _ := joinLayout(q, rulesets, r.ID)
		for _, s := range seats {
			js := JoinSeat{ID: s.ID, Kind: s.Kind, Label: s.Label(), Held: s.Device != ""}
			if layout != nil && s.Kind == SeatJudge {
				if a := layout.Assignments[s.Number]; a.Standby() {
					js.Position = "standby"
				} else {
					js.Position = a.String()
				}
			}
			jr.Seats = append(jr.Seats, js)
		}
		info.Rings = append(info.Rings, jr)
	}
	return info, nil
}

// joinLayout is the layout the join screen shows a ring's seats under: the
// current routine's event's, or before the ring has started the first event's
// in running order. Nil when the ring has nothing to run.
func joinLayout(q DB, rulesets *Rulesets, ringID string) (*Layout, error) {
	var event *Event
	current, err := CurrentEntries(q, ringID)
	if err != nil {
		return nil, err
	}
	if len(current) > 0 {
		entry, err := GetEntry(q, current[0])
		if err != nil {
			return nil, err
		}
		if entry != nil {
			if event, err = GetEvent(q, entry.EventID); err != nil {
				return nil, err
			}
		}
	}
	if event == nil {
		order, err := RunningOrder(q, ringID)
		if err != nil {
			return nil, err
		}
		if len(order) == 0 {
			return nil, nil
		}
		event = &order[0].Event
	}
	return LayoutFor(q, rulesets, ringID, event.Ruleset)
}

// JoinURL is the address a seat's scannable code encodes (4.7): the server
// address, ring and seat, and the join code where one is set, since the
// venue LAN is trusted (C3).
func JoinURL(base, ringID, seatID, joinCode string) string {
	v := url.Values{"ring": {ringID}, "seat": {seatID}}
	if joinCode != "" {
		v.Set("code", joinCode)
	}
	return strings.TrimSuffix(base, "/") + "/join?" + v.Encode()
}

// ---- commands ----

func init() {
	register("device.register", func() Command { return &DeviceRegister{} })
	register("device.label", func() Command { return &DeviceLabel{} })
	register("device.standby", func() Command { return &DeviceStandby{} })
	register("device.language", func() Command { return &DeviceLanguage{} })
}

// DeviceRegister gives a device its identity on first contact (4.6). The
// gateway issues it; the id is the server's.
type DeviceRegister struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func (c *DeviceRegister) Kind() string   { return "device.register" }
func (c *DeviceRegister) Target() string { return c.ID }

func (c *DeviceRegister) prepare(p *prep) error {
	if err := requireCompetition(p); err != nil {
		return err
	}
	c.ID = p.newID()
	if c.Label == "" {
		c.Label = "Device " + c.ID[len(c.ID)-4:]
	}
	return nil
}

func (c *DeviceRegister) apply(tx *sql.Tx) error {
	return exec(tx, "INSERT INTO devices(id, label, ring_id, standby, language) VALUES (?, ?, '', 0, '')", c.ID, c.Label)
}

func requireDevice(p *prep, id string) (*Device, error) {
	d, err := GetDevice(p.tx, id)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, reject(CodeNotFound, "device", "no such device")
	}
	return d, nil
}

// DeviceLabel relabels a device (19.7).
type DeviceLabel struct {
	Device string `json:"device"`
	Label  string `json:"label"`
}

func (c *DeviceLabel) Kind() string   { return "device.label" }
func (c *DeviceLabel) Target() string { return c.Device }

func (c *DeviceLabel) prepare(p *prep) error {
	if _, err := requireDevice(p, c.Device); err != nil {
		return err
	}
	return nonEmpty(c.Label, "label")
}

func (c *DeviceLabel) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE devices SET label=? WHERE id=?", c.Label, c.Device)
}

// DeviceStandby joins a ring as a standby device (4.10), or moves a device to
// another ring as standby (19.7); any seat it held is released. A device
// does it for itself, or the organizer for it.
type DeviceStandby struct {
	Device   string `json:"device"`
	Ring     string `json:"ring"`
	Released string `json:"released,omitempty"`
}

func (c *DeviceStandby) Kind() string   { return "device.standby" }
func (c *DeviceStandby) Target() string { return c.Device }

func (c *DeviceStandby) prepare(p *prep) error {
	if p.req.Actor.Kind == store.ActorDevice && c.Device == "" {
		c.Device = p.req.Actor.ID
	}
	if p.req.Actor.Kind == store.ActorDevice && c.Device != p.req.Actor.ID {
		return reject(CodeNotEntitled, "device", "a device can only place itself on standby")
	}
	if _, err := requireDevice(p, c.Device); err != nil {
		return err
	}
	if err := requireActiveRing(p, c.Ring); err != nil {
		return err
	}
	seat, err := SeatOfDevice(p.tx, c.Device)
	if err != nil {
		return err
	}
	c.Released = ""
	if seat != nil {
		if seat.Kind == SeatHead && p.req.Actor.Kind != store.ActorUser {
			return reject(CodeWrongState, "device", "the head judge seat is given up only by the organizer")
		}
		c.Released = seat.ID
	}
	return nil
}

func (c *DeviceStandby) apply(tx *sql.Tx) error {
	if err := exec(tx, "UPDATE seats SET device='' WHERE device=?", c.Device); err != nil {
		return err
	}
	if err := exec(tx, "DELETE FROM pending_moves WHERE device=?", c.Device); err != nil {
		return err
	}
	return exec(tx, "UPDATE devices SET ring_id=?, standby=1 WHERE id=?", c.Ring, c.Device)
}

// DeviceLanguage records the device's chosen language (20.5).
type DeviceLanguage struct {
	Device   string `json:"device"`
	Language string `json:"language"`
}

func (c *DeviceLanguage) Kind() string   { return "device.language" }
func (c *DeviceLanguage) Target() string { return c.Device }

func (c *DeviceLanguage) prepare(p *prep) error {
	if p.req.Actor.Kind == store.ActorDevice && c.Device == "" {
		c.Device = p.req.Actor.ID
	}
	if p.req.Actor.Kind == store.ActorSeat {
		seat, _ := GetSeat(p.tx, p.req.Actor.ID)
		if seat != nil && c.Device == "" {
			c.Device = seat.Device
		}
	}
	if _, err := requireDevice(p, c.Device); err != nil {
		return err
	}
	switch c.Language {
	case "en", "zh":
		return nil
	}
	return reject(CodeInvalid, "language", "the languages are en and zh")
}

func (c *DeviceLanguage) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE devices SET language=? WHERE id=?", c.Language, c.Device)
}

// bindDevice binds a device to a seat: it leaves any seat it held and its
// standby place, and its ring becomes the seat's.
func bindDevice(tx *sql.Tx, seat, device string) error {
	if err := bind(tx, seat, device); err != nil {
		return err
	}
	if err := exec(tx, "DELETE FROM pending_moves WHERE device=?", device); err != nil {
		return err
	}
	return exec(tx, "UPDATE devices SET ring_id=(SELECT ring_id FROM seats WHERE id=?), standby=0 WHERE id=?", seat, device)
}

// waitingMoves lists the seat moves queued for a ring's next event change
// (4.5), in the order they were asked for, with the seat each device leaves and
// the device it replaces as they are when the moves are made one after another.
func waitingMoves(q DB, ringID string) ([]SeatTaken, error) {
	moves, err := queryAll(q, func(row scanner) (SeatTaken, error) {
		var m SeatTaken
		return m, row.Scan(&m.Seat, &m.Device)
	}, "SELECT seat_id, device FROM pending_moves WHERE ring_id=? ORDER BY rowid", ringID)
	if err != nil || len(moves) == 0 {
		return nil, err
	}
	seats, err := HeldSeats(q)
	if err != nil {
		return nil, err
	}
	holder, seatOf := map[string]string{}, map[string]string{} // device by seat, seat by device
	for _, s := range seats {
		holder[s.ID], seatOf[s.Device] = s.Device, s.ID
	}
	for i := range moves {
		m := &moves[i]
		m.MovedFrom, m.Replaced = seatOf[m.Device], holder[m.Seat]
		delete(holder, m.MovedFrom)
		delete(seatOf, m.Replaced)
		holder[m.Seat], seatOf[m.Device] = m.Device, m.Seat
	}
	return moves, nil
}

// PendingMove is a reassignment waiting for the ring's next event change.
type PendingMove struct {
	Device string `json:"device"`
	SeatID string `json:"seat"`
	RingID string `json:"ring"` // the ring whose event change applies it
}

// PendingMoves lists the moves queued for a ring.
func PendingMoves(q DB, ringID string) ([]PendingMove, error) {
	return queryAll(q, func(row scanner) (PendingMove, error) {
		var m PendingMove
		if err := row.Scan(&m.Device, &m.SeatID, &m.RingID); err != nil {
			return m, err
		}
		return m, nil
	}, "SELECT device, seat_id, ring_id FROM pending_moves WHERE ring_id=? ORDER BY device", ringID)
}

func describeDuration(d time.Duration) string {
	return fmt.Sprint(d.Round(time.Second))
}
