package health

import (
	"cmp"
	"slices"
	"time"
)

// A ring's displays. A display needs no login and has no identity (14.1), so
// it is known by its ring and the host it connects from, which keeps its
// figures together when its page reconnects. What is known of one serves the
// readiness check (19.11) and is held in memory only: no history is stored
// and no alert is raised, both of which belong to devices.

type displayKey struct{ ring, host string }

type display struct {
	state
	conns int
}

// DisplayConnected records a connection of a ring's display.
func (m *Monitor) DisplayConnected(ring, host string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for k, d := range m.displays {
		if d.conns == 0 && now.Sub(d.lastSeen) > m.thresholds.Window {
			delete(m.displays, k)
		}
	}
	k := displayKey{ring, host}
	d := m.displays[k]
	if d == nil {
		d = &display{state: state{label: host, rating: Unknown}}
		m.displays[k] = d
	}
	if d.conns == 0 {
		d.since = now
	}
	d.conns++
	d.connected, d.lastSeen = true, now
}

// DisplayDisconnected records a display's connection ending.
func (m *Monitor) DisplayDisconnected(ring, host string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.displays[displayKey{ring, host}]
	if d == nil || d.conns == 0 {
		return
	}
	if d.conns--; d.conns == 0 {
		d.connected, d.lastDisco = false, m.now()
	}
}

// DisplayHeartbeat takes a display's figures and the round trip the gateway
// measured. One that arrives after the connection ended is dropped.
func (m *Monitor) DisplayHeartbeat(ring, host string, rtt time.Duration, f Figures) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.displays[displayKey{ring, host}]
	if d == nil || !d.connected {
		return
	}
	now := m.now()
	d.lastSeen = now
	d.add(Sample{At: now, RTT: rtt, Figures: f}, m.thresholds.Window)
}

// Displays returns the displays a ring has now, rated as a seated device is,
// by host. One that has gone silent for as long as makes a device failing is
// left out: a screen switched off at the wall does not close its connection.
func (m *Monitor) Displays(ring string) []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	var out []Status
	for k, d := range m.displays {
		if k.ring != ring || !d.connected || now.Sub(d.lastSeen) > m.thresholds.MissedFailing {
			continue
		}
		m.rate(&d.state, true)
		out = append(out, m.statusOf("", &d.state))
	}
	slices.SortFunc(out, func(a, b Status) int { return cmp.Compare(a.Label, b.Label) })
	return out
}
