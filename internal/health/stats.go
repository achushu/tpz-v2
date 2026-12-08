package health

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Measurement of the health history (task 48, D18): the rehearsal's
// figures per device and overall, and thresholds proposed from them. The
// proposal is a starting point the organizer reviews; it never applies
// itself.

// DeviceStats summarises one device's samples.
type DeviceStats struct {
	Device  string `json:"device"`
	Label   string `json:"label,omitempty"`
	Samples int    `json:"samples"`
	// Round-trip percentiles and the jitter (median absolute deviation
	// from the median, as evaluate measures it).
	RTTp50 time.Duration `json:"rtt_p50"`
	RTTp95 time.Duration `json:"rtt_p95"`
	RTTp99 time.Duration `json:"rtt_p99"`
	RTTMax time.Duration `json:"rtt_max"`
	Jitter time.Duration `json:"jitter"`
	// Reconnects, reloads and client errors over the period; Background
	// is the share of samples with the page in the background.
	Reconnects int     `json:"reconnects"`
	Reloads    int     `json:"reloads"`
	Errors     int     `json:"errors"`
	Background float64 `json:"background"`
	// Largest clock jump and offset seen.
	ClockJump   time.Duration `json:"clock_jump"`
	ClockOffset time.Duration `json:"clock_offset"`
	// Battery drain in percentage points per hour while not charging, when
	// the browser reported a battery.
	BatteryPerHour float64 `json:"battery_per_hour,omitempty"`
	// Gaps longer than the heartbeat interval between samples: how many,
	// and the longest, which is what MissedFailing must tolerate.
	Gaps       int           `json:"gaps"`
	LongestGap time.Duration `json:"longest_gap"`
}

// Summary is the measurement over a period.
type Summary struct {
	Since   time.Time     `json:"since"`
	Until   time.Time     `json:"until"`
	Devices []DeviceStats `json:"devices"`
	Overall DeviceStats   `json:"overall"`
	// Current are the thresholds in force; Suggested those the figures
	// propose (D18); Notes explain each suggestion.
	Current   Thresholds `json:"current"`
	Suggested Thresholds `json:"suggested"`
	Notes     []string   `json:"notes"`
}

// Stats measures the stored history since a time (19.8).
func (m *Monitor) Stats(since time.Time) (*Summary, error) {
	m.mu.Lock()
	th := m.thresholds
	now := m.now()
	m.mu.Unlock()
	rows, err := m.db.Query("SELECT device, at, rtt_ms, figures FROM samples WHERE at>=? ORDER BY device, at", since.UnixNano())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type acc struct {
		rtts    []time.Duration
		samples []Sample
	}
	byDev := map[string]*acc{}
	var order []string
	for rows.Next() {
		var dev, fig string
		var at, rtt int64
		if err := rows.Scan(&dev, &at, &rtt, &fig); err != nil {
			return nil, err
		}
		a := byDev[dev]
		if a == nil {
			a = &acc{}
			byDev[dev] = a
			order = append(order, dev)
		}
		s := Sample{At: time.Unix(0, at).UTC(), RTT: time.Duration(rtt) * time.Millisecond}
		json.Unmarshal([]byte(fig), &s.Figures)
		a.rtts = append(a.rtts, s.RTT)
		a.samples = append(a.samples, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	labels := map[string]string{}
	if lr, err := m.db.Query("SELECT device, label FROM seen"); err == nil {
		for lr.Next() {
			var d, l string
			if lr.Scan(&d, &l) == nil {
				labels[d] = l
			}
		}
		lr.Close()
	}
	sum := &Summary{Since: since, Until: now, Current: th}
	var all acc
	for _, dev := range order {
		a := byDev[dev]
		ds := summarise(a.samples, th.HeartbeatInterval)
		ds.Device, ds.Label = dev, labels[dev]
		sum.Devices = append(sum.Devices, ds)
		all.samples = append(all.samples, a.samples...)
	}
	sort.SliceStable(all.samples, func(i, j int) bool { return all.samples[i].At.Before(all.samples[j].At) })
	sum.Overall = summarise(all.samples, th.HeartbeatInterval)
	sum.Overall.Device = "all"
	// Gaps across devices mean nothing; take the longest per device.
	sum.Overall.Gaps, sum.Overall.LongestGap = 0, 0
	for _, d := range sum.Devices {
		sum.Overall.Gaps += d.Gaps
		if d.LongestGap > sum.Overall.LongestGap {
			sum.Overall.LongestGap = d.LongestGap
		}
	}
	sum.Suggested, sum.Notes = Suggest(sum, th)
	return sum, nil
}

// summarise computes the figures of one sample series.
func summarise(samples []Sample, interval time.Duration) DeviceStats {
	ds := DeviceStats{Samples: len(samples)}
	if len(samples) == 0 {
		return ds
	}
	rtts := make([]time.Duration, len(samples))
	for i, s := range samples {
		rtts[i] = s.RTT
	}
	sorted := append([]time.Duration(nil), rtts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	ds.RTTp50, ds.RTTp95, ds.RTTp99, ds.RTTMax = percentile(sorted, 50), percentile(sorted, 95), percentile(sorted, 99), sorted[len(sorted)-1]
	_, ds.Jitter = stats(rtts)
	background := 0
	var firstBattery, lastBattery *float64
	var firstAt, lastAt time.Time
	for i, s := range samples {
		ds.Reconnects += s.Reconnects
		ds.Reloads += s.Reloads
		if s.Errors > ds.Errors {
			ds.Errors = s.Errors
		}
		if !s.Visible {
			background++
		}
		if j := s.WallJump; j > ds.ClockJump || -j > ds.ClockJump {
			ds.ClockJump = j
			if ds.ClockJump < 0 {
				ds.ClockJump = -ds.ClockJump
			}
		}
		if o := s.WallOffset; o > ds.ClockOffset || -o > ds.ClockOffset {
			ds.ClockOffset = o
			if ds.ClockOffset < 0 {
				ds.ClockOffset = -ds.ClockOffset
			}
		}
		if s.Battery != nil && (s.Charging == nil || !*s.Charging) {
			if firstBattery == nil {
				firstBattery, firstAt = s.Battery, s.At
			}
			lastBattery, lastAt = s.Battery, s.At
		}
		if i > 0 {
			if gap := s.At.Sub(samples[i-1].At); gap > interval {
				ds.Gaps++
				if gap > ds.LongestGap {
					ds.LongestGap = gap
				}
			}
		}
	}
	ds.Background = float64(background) / float64(len(samples))
	if firstBattery != nil && lastAt.Sub(firstAt) >= 10*time.Minute {
		hours := lastAt.Sub(firstAt).Hours()
		ds.BatteryPerHour = (*firstBattery - *lastBattery) * 100 / hours
	}
	return ds
}

func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	i := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(sorted) {
		i = len(sorted) - 1
	}
	return sorted[i]
}

// Suggest proposes thresholds from the measurement (D18): a healthy device
// at the rehearsal must rate good with room to spare, so the degraded
// limits sit at twice the 95th percentile seen, with floors below which
// a limit would flag normal Wi-Fi; the failing limit for missed heartbeats
// tolerates the longest gap a device that came back had. Anything the
// figures say nothing about keeps its current value.
func Suggest(s *Summary, cur Thresholds) (Thresholds, []string) {
	out := cur
	var notes []string
	o := s.Overall
	if o.Samples < 20 {
		return out, []string{"too few samples to propose thresholds; run the rehearsal with heartbeats from every device"}
	}
	round := func(d time.Duration) time.Duration {
		return (d + 25*time.Millisecond) / (50 * time.Millisecond) * (50 * time.Millisecond)
	}
	floor := func(d, min time.Duration) time.Duration {
		if d < min {
			return min
		}
		return d
	}
	out.LatencyDegraded = floor(round(2*o.RTTp95), 200*time.Millisecond)
	notes = append(notes, fmt.Sprintf("latency_degraded %s: twice the 95th percentile round trip (%s), floor 200 ms", out.LatencyDegraded, o.RTTp95))
	out.JitterDegraded = floor(round(2*o.Jitter), 100*time.Millisecond)
	notes = append(notes, fmt.Sprintf("jitter_degraded %s: twice the jitter seen (%s), floor 100 ms", out.JitterDegraded, o.Jitter))
	out.LatencyRising = floor(out.LatencyDegraded/2, 100*time.Millisecond)
	notes = append(notes, fmt.Sprintf("latency_rising %s: half of latency_degraded", out.LatencyRising))
	missed := 5 * cur.HeartbeatInterval
	if o.LongestGap > 0 && o.LongestGap < 2*time.Minute {
		// A gap a device survived is a Wi-Fi blink, not a failure.
		missed = floor(round(o.LongestGap+cur.HeartbeatInterval), missed)
	}
	out.MissedFailing = missed
	notes = append(notes, fmt.Sprintf("missed_failing %s: five heartbeat intervals, or the longest gap a device came back from (%s) plus one interval", out.MissedFailing, o.LongestGap))
	if o.ClockJump > 0 {
		out.ClockJump = floor(round(2*o.ClockJump), cur.ClockJump)
		notes = append(notes, fmt.Sprintf("clock_jump %s: twice the largest jump seen (%s), never below the current value", out.ClockJump, o.ClockJump))
	}
	maxReconnects := 0
	for _, d := range s.Devices {
		if d.Reconnects > maxReconnects {
			maxReconnects = d.Reconnects
		}
	}
	hours := s.Until.Sub(s.Since).Hours()
	if hours > 0 && maxReconnects > 0 {
		perWindow := float64(maxReconnects) / hours * cur.Window.Hours()
		if n := int(math.Ceil(perWindow*2)) + 1; n > cur.ReconnectsDegraded {
			out.ReconnectsDegraded = n
			notes = append(notes, fmt.Sprintf("reconnects_degraded %d: the busiest device reconnected %d times in %.1f h; twice that rate per window plus one", n, maxReconnects, hours))
		}
	}
	if len(notes) > 0 {
		notes = append(notes, "review before applying: a limit below what healthy devices showed would alert all day; one far above would alert too late (19.4)")
	}
	return out, notes
}

// Render prints the summary as text for the terminal.
func (s *Summary) Render() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "health history %s to %s: %d devices, %d samples\n", s.Since.Local().Format("2006-01-02 15:04"), s.Until.Local().Format("2006-01-02 15:04"), len(s.Devices), s.Overall.Samples)
	fmt.Fprintf(&sb, "%-24s %7s %7s %7s %7s %7s %6s %5s %5s %6s %9s\n", "device", "samples", "p50", "p95", "p99", "jitter", "reconn", "reload", "bkgd%", "gaps", "longest")
	line := func(d DeviceStats) {
		name := d.Label
		if name == "" {
			name = d.Device
		}
		if len(name) > 24 {
			name = name[:24]
		}
		fmt.Fprintf(&sb, "%-24s %7d %7s %7s %7s %7s %6d %5d %5.0f %6d %9s\n", name, d.Samples, ms(d.RTTp50), ms(d.RTTp95), ms(d.RTTp99), ms(d.Jitter), d.Reconnects, d.Reloads, d.Background*100, d.Gaps, d.LongestGap.Round(time.Second))
	}
	for _, d := range s.Devices {
		line(d)
	}
	line(s.Overall)
	sb.WriteString("\nsuggested thresholds (D18):\n")
	for _, n := range s.Notes {
		fmt.Fprintf(&sb, "  - %s\n", n)
	}
	b, _ := json.MarshalIndent(s.Suggested, "  ", "  ")
	fmt.Fprintf(&sb, "  %s\n", b)
	return sb.String()
}

func ms(d time.Duration) string { return fmt.Sprintf("%dms", d.Milliseconds()) }
