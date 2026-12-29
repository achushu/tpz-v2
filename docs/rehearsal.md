# Rehearsal plan and health thresholds

The mock competition before first use at an event (task 48; 19.3, 19.4, 19.11, 20.1–20.4, 20.8,
22.3, 22.6; D18). It is run with the real device inventory and real judges, set up the evening
before and left running overnight, and it has two products: the list of what did not work, and the
default health and readiness thresholds, which are set from what it measures.

Nothing in this plan can be automated: the build's tests simulate the clients and the network, the
rehearsal tells whether the real tablets, the real access point and the real people behave as
assumed. Record the result of every step in the table at the end.

## Before the evening

- The server machine set up per [competition-setup.md](competition-setup.md): fixed address,
  mains power, sleep disabled, backup location on another disk, `tpz serve` started, the start-up
  line showing the expected address with no warning.
- A competition imported with at least two rings, one IWUF event (ten judge seats) and USWU events
  with pairing allowed; competitors and entries enough for an hour of judging per ring.
- Every tablet charged, on the venue LAN, screen and sleep timeouts set per the setup guide where
  the browser offers no wake lock (plain HTTP).
- The relay host set up per [relay-host.md](relay-host.md), with its isolation tests run and
  recorded on that machine.

## The evening

1. Seat every device by scanning its seat code (4.7). Confirm on the operations view that each
   seat shows its device with rating *good* and the right application version.
2. Run the readiness check for the venue (19.11). Fix every *fail*; note every *warn* and
   *check manually* and what was done about it.
3. Judge one full routine per ring, including a pair on a USWU ring and an IWUF routine with marks,
   scores and a checklist. Confirm the display shows the result for the configured time.
4. Pause the competition (19.10). Leave everything on and walk away.

## Overnight

Nothing is touched. Tablets sleep, the access point does whatever it does at night, the server keeps
recording health history without raising alerts for devices that drop.

## The morning (22.3, 22.6)

1. Wake each tablet by tapping it; do nothing else. Each must reconnect, resynchronise and be ready
   within 5 seconds, showing *not ready* until it is (22.7). Note any device that needed a reload or
   a rejoin: that is a defect.
2. Resume the competition. The readiness check runs itself; it must pass for every ring, and no
   alert may have been raised during the pause (19.10).
3. `tpz health-stats -since 16h` shows which devices dropped overnight and came back, and the
   longest gap each survived.

## The day

Run at least two hours of judging across the rings while doing each of these, once each, at an
announced time so that the organizer can watch the operations view:

| # | Exercise | What to watch |
|---|---|---|
| 1 | **Device swap**: put a standby device into a judge seat mid-routine (4.10). | The judge's inputs so far are on the new device; the old one shows a blocking "replaced" message (20.8); the alert names both devices. |
| 2 | **Dying tablet**: a judge's tablet runs its battery down or is switched off mid-routine. | The alert comes before the device dies where the battery was reported (19.4); the head judge enters the score on the position's behalf (11.9) or the organizer hands the seat over; the routine completes. |
| 3 | **Ruleset change mid-ring**: an IWUF event finishes and a USWU event starts on the same ring, five judges released, seats reduced to five (D23). | Every remaining device changes panel position with no action; inputs land on the right positions. |
| 4 | **Pairs**: a pair formed with the next entry and one across an event boundary (23). | Both judged, both published together, the display shows each result for the full time. |
| 5 | **Judge moved to another ring** immediately (13.8). | The device shows its new ring, seat and position without a reload (20.10). |
| 6 | **Wi-Fi blink**: a tablet is carried out of range for a minute while holding a submitted score. | The score is queued, the connection indicator says so, and it is sent on return without the judge doing anything (16.4, 16.8). |
| 7 | **Access point restart** during judging. | Every device reconnects by itself within the reconnect ceiling; nothing is lost; the head judges see at most a brief *offline*. |
| 8 | **Server restart** (close the terminal, start `tpz serve` again). | Every ring returns to its state; every client resumes its seat (17.2, 17.3). |
| 9 | **Machine swap** per [backup-and-swap.md](backup-and-swap.md), with the replacement at the same address. | Devices reconnect without being seated again. |
| 10 | **Corrected result**: reopen a published routine, adjust, publish again (12). | The display, the results page and the relay's page show the corrected value; the audit trail shows both. |
| 11 | **"Ready?" request** from the organizer (19.13). | The prompt is non-blocking on every device; the readiness check shows which seats confirmed. |
| 12 | **Messages**: the organizer sends a device a message and asks it to identify itself (19.7). | Noticeable, not modal, no focus taken (20.8). |

Also note, from the judges: anything that needed a precise tap, a hover or a keyboard (20.1); any
screen where ring, seat, position, event or competitor was not visible (20.3); any confirmation that
got in the way of a routine action (20.4); any text that was wrong or unclear in either language.

## Setting the thresholds (D18)

After the day, with the server still over the competition location:

```bash
tpz health-stats -location competition -since 36h
```

prints, per device and overall, the round-trip percentiles, jitter, reconnects, reloads, background
share, clock jumps and the gaps each device survived, then the thresholds it proposes and why:

- `latency_degraded` is twice the overall 95th percentile round trip, never below 200 ms, so that
  the network as it was all day rates *good* with room, and a device at twice that stands out.
- `jitter_degraded` is twice the jitter seen, never below 100 ms; `latency_rising` is half of
  `latency_degraded`.
- `missed_failing` is five heartbeat intervals, or the longest gap a device came back from plus one
  interval when that is longer: a blink the tablets survive must not be called a failure.
- `clock_jump` is twice the largest jump seen, never lower than the current value.
- `reconnects_degraded` rises when the busiest healthy device reconnected more often than the
  current limit would allow in a window.
- Battery, queued inputs, unacknowledged commands and client errors keep their values: their meaning
  does not depend on the venue.

Review the proposal against what the day felt like — an alert that came too late, one that cried
wolf — and enter the values on the **Settings** page, under *Health thresholds*. They apply at once and are
kept in the competition location across restarts. Then change the defaults in
`internal/health/health.go` (`DefaultThresholds`) to the agreed values, with the rehearsal's date,
so that the next competition starts from them.

## Record

| Step | Result | Follow-up |
|---|---|---|
| Evening readiness | | |
| Morning wake (per device type) | | |
| Exercises 1–12 | | |
| Judges' notes | | |
| Thresholds set | | |
| Relay isolation tests ([relay-host.md](relay-host.md)) | | |
