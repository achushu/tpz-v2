# Organizer's guide

Running the day from the organizer application (task 52; Requirements 2, 13, 15, 17, 19, 24, 25).
Setup beforehand is in [competition-setup.md](competition-setup.md). This guide is written from the
system as built; it is revised after each rehearsal ([rehearsal.md](rehearsal.md)) with what the day
showed.

The organizer application runs on the laptop at `<address>/admin`; the server opens it in the
laptop's browser when it starts. Its pages are in the header;
the connection badge shows whether the server is reachable. Unlike the judging applications, it
disables its controls while offline and says so: an organizer change is never queued (16.4).

## Before the first routine

1. **Operations → Readiness.** Every item should pass. *Warn* on a seat means the device is
   degraded; *fail* means the seat is empty or its device is disconnected or failing. Each ring's
   *Display* item is judged the same way, except that a ring with no display connected is a *warn*,
   because it can be judged without one; the venue board does not count as a ring's display. The
   server items cover the store, the disk, the backup location, power and the address.
2. **Operations → Rings.** Each ring card shows the seats with their devices and ratings. Use
   **Ready?** to ask a ring's devices to confirm; each judge taps once, and the seat shows *answered
   Ready* (19.13).
3. **Settings → Backups.** Backups are taken every 15 minutes into a folder `backups` beside the
   competition's, which is on the same disk: choose a location on another one. Press **Back up now** once so
   that the first file exists (17.5).
4. **Settings → Judging → Auto-advance after publishing.** It is *on* unless you turn it off: each ring
   moves to its next entry 8 seconds after a publish (the delay is the setting below it), into the next
   event too, without the head judge pressing **Next** (5.7, 5.8). Turn it *off* if head judges are to
   call every entry themselves.
5. **Settings → Judging → Seconds to undo a submitted score.** A judge's tablet holds a submitted score
   for this long, with an **Undo** button, before sending it (7.10): 2 seconds unless you change it,
   any whole number from 0 to 10, and 0 for no undo, so that **Submit** sends at once. It applies to
   every ring from the next score on. A score is not with the head judge until the time has run out,
   so a long time slows every routine by as much.
6. **Settings → Public results** if results are to be shown outside the venue: make results public,
   choose the name format and turn the feed on; under *Relay keys* below it issue a key for each relay (25).

## During the day

- **Watch the Operations page.** The alert count is on its tab. An alert names the seat and ring and
  suggests the remedy (19.5): most often *put a standby device into the seat*. Dismiss alerts you
  have dealt with; they stay in the list for review.
- **Device actions** (Operations → Devices): identify (the device shows its label full-screen), send a
  message, reload the application, release the seat, move the device to a seat or a ring. The
  message is non-blocking on the judge's screen (20.8).

### Swapping a device (4.10, 19.7)

1. Have the standby tablet join the ring as standby (scan the ring's standby code, or *Join as
   standby*). It appears under the ring card.
2. In the seat's menu choose the standby device. That is the whole action: the seat moves, the new
   device shows the seat's inputs so far, and the old device shows a blocking "replaced" message.
3. If the old device later comes back with inputs it never sent, they are reported, never applied
   (16.8).

### A failing device mid-routine (11.9, 19.4)

- A **score** position: the head judge can enter the judge's score on the position's behalf, marked as
  such everywhere; or swap the device.
- A **marks or checklist** position: swap the device; until then the two remaining judges' agreement
  carries the panel, and the routine still completes (D2, D5).

### Day-of changes (13)

The **Roster** and **Events & rings** boards edit everything that can be imported: add, rename,
reorder, withdraw and reinstate, split and merge events. A click on an event's row opens its card, and
**Move to…** in the card takes it to a place in any ring: choose the ring, then the event it goes before, by
the number it has on the board. The row of an event or a competitor that has moved pulses for a moment at its
new place.

A click on a competitor's row, or its **Edit**, opens their card under it. It lists every event they are
entered in, each with **Withdraw**, or **Reinstate** once withdrawn; **Withdraw from all…** withdraws them from
every event still to come, and results already published stay. An entry can also be withdrawn with **⋮** on its
row in the event, or taken to another event with **Move to…** there, until it has its first score. A late
competitor is entered in events, ticked in the form, as they are added; one already on the roster with
**Enter in…** in their card, which takes effect as the event is chosen. A competitor entered twice is merged
into the other from its card. What is typed in the card is kept only with **Save**.

A change that touches a ring's current routine asks for confirmation and is told to
that ring's head judge (13.4). If the current competitor is withdrawn or goes to another ring, the head
judge's *Next* goes on from where the ring stood (5.3). Every change on these boards has an **Undo** in the
header, which puts what was moved back where it was (13.9); only a ruleset change that discarded inputs has
none. Changes appear on the devices without any action by the judges (20.10).

An event's row on the board says how far it is: upcoming, on the floor, how many of its results are
published, or done. It also shows when the event is estimated to start and how long it takes, and each ring
when it finishes, so that a move shows at once whether it balances the rings (26.1). Before the day, enter a
**Planned start** at the top of the page to see times; a ring that starts at another hour is given its own, and
clearing that gives it the competition's again. Without a planned start the page shows only how long each event
and ring takes, until the competition starts. A ring that has begun, or whose planned start has passed, is
counted from now (26.13).

The estimates start from typical times for the ruleset and level and follow each event's own pace as it runs
(26.4). They cannot foresee a pause between events: enter every **break** you plan on the ring's card on
**Operations**, not only lunch, or the ring will finish later than it says.

Two things are marked in orange, on the event's row and on the entry's in its card:

- **passed, not published**: the ring has gone past the entry, because the competitor was absent, was entered
  late in an event already passed, or had their result reopened. *Next* does not come to it again (5.3): move
  the entry or its event behind the ring's place, withdraw it, or have the head judge choose it in the event
  order. The ring's card on **Operations** lists them too (13.11).
- **due in two rings**: the competitor's estimated times in two rings overlap or leave less than ten minutes
  between. The entry's row names the other ring, event and time (26.12).

A wrong **declared difficulty** is yours to correct, on the **Events & rings** page: open the event,
press **⋮** on the competitor's row and choose **Edit nandu**, which is there only where the ruleset has
difficulty. The head judge sees the declaration but cannot change it. Correcting it for a routine on the
floor discards the checklists given against the old one, after a warning, and tells the head judge (9.5).

### A corrected roster from the host (2.6)

Import the corrected file on the **Competition** page. The preview shows what changes, record by record
under *Changes*; routines with inputs are shown as conflicts and skipped; nothing changes until you confirm. Resemblances (same
normalised name, different key) are yours to resolve; they are never merged automatically (2.8).

The file's order is followed: an event the file has at another place in its ring, or an entry at
another place in its event, is moved there and shown as an *order* change. The event a ring is on is
not moved by an import; it is shown as a conflict, to move on the **Events** board or by importing
again once the ring has moved on (13.4). Events and entries that are missing from the file are left as
they are: retire or withdraw them on the **Events** board.

### Changing a ring's judges or ruleset (D23)

A ring moving from an IWUF event (ten judges) to a USWU event (five) first has its spare seats
released (Operations → Devices → release) and then its seat count reduced on the **Seats & layouts** page. The
layout for the next event is proposed for the seats that remain; the judges' positions change on their
screens when the ring moves to the event. The other direction — five seats to an IWUF event — is not
possible: the ruleset needs ten.

### Pause and resume (19.10)

**Pause**, in the header of every page, at lunch and overnight: health is still recorded but no alerts are raised for devices that
sleep or drop. **Resume** runs the readiness check again.

### Backups and a crashed server (17)

Backups run on the schedule without pausing anything; **Back up now** before a risky change. If the
server program stops, start it again over the same location: every ring returns to its state and the
devices reconnect by themselves (17.2, 17.3). If the machine is lost, follow
[backup-and-swap.md](backup-and-swap.md).

### A fix arrives during the competition (1.9)

A new version comes as a package, a small zip of the same kind the installation was made from. On the server machine, **About → Software
update**: choose the zip, read which version it is, then **Update and restart**. The
server installs it and restarts by itself in under a minute; the devices reconnect and load the new
version on their own, and every ring is where it was. Pick a moment between routines: the page names
any ring where one is being judged and asks again. If the new version does not start, the one from
before is put back and runs again, and the page says so.
[competition-setup.md](competition-setup.md#updating-the-program) has the rest, including how to go
back.

## Results (15, 24)

- **Results → Standings** shows each event's standings as published, with ties marked and the
  tie-break values shown. A tie the ruleset cannot break is resolved here, with the order and a
  reason, and is recorded as manual (15.3). Where an event's ruleset has deduction codes, a
  **Deduction codes** column lists the codes that counted against each competitor's result; point at
  a code for its panel and amount. Only the organizer sees it: the public results never list them
  (15.8).
- **All-around** needs the labels its groups use (age group and gender by default) on every
  competitor; those without are listed as unassigned (24.7). Count, qualifying minimum, grouping and
  counted events are on the tab.
- **Exports**: CSV per event or for the competition, with judges' inputs and adjustments in the
  detailed export (15.5, 15.6); the all-around CSV; the printable page at `<address>/results`.
- **Audit**: the trail for a routine, event, ring or seat, shown as soon as it is chosen and
  exportable; *how was this calculated* on any published result (18). A standings row, opened, has
  a link to its routine's trail.
- **Everything is saved card by card**, the same way on every page: what you change in a card, chosen or
  typed, waits for the card's *Save*. Until then the card has a dashed orange border and none of it is in
  force; *Discard* puts it back. A message at the bottom of the screen says that it was saved, or why not. If
  somebody else changes what you are editing, your change is kept and the message gives the other value. The page
  asks before you leave a card that is not saved (20.19).
- **The settings of the whole competition** are on the *Settings* page. Planned starts, the timing
  estimates and the all-around are on their own pages, *Events & rings*, *Timing* and *Results*.
- **What waits for you** is counted on the tabs: open alerts on *Operations*, ties to resolve on
  *Results*, seats to configure on *Seats & layouts*.

## The relay (25)

A relay serves the public results page to phones on the venue's guest Wi-Fi or any other network,
from its own copy of the feed. Issue it a key on **Settings → Relay keys**, give the relay machine
the feed address and the key ([relay-host.md](relay-host.md)), and watch it on the Operations page:
its last fetch and how many revisions behind it is. A silent relay raises an alert; revoke a key the
moment a relay is lost.

## Compression

**Settings → Compression** has three settings, all *on* unless you turn one off: the applications' files,
the devices' connections, and the feed with what the relays send to phones. Compressed, the same data
crosses the network at a fraction of its size, which matters most on a busy or weak Wi-Fi; nothing
shown on any screen depends on it. Leave them on. Turn one off only to rule compression out when a
device or a network misbehaves: the files and the relays follow at once, and a device's connection the
next time it connects (reload its page, or wait for it to reconnect).

## End of day

1. Finish the last ring; export the results CSV (Results) and the competition log file (Settings →
   Backups → Complete backup).
2. Press **Finish** in the header, which asks once (or **Pause** for a multi-day event).
3. Leave the server running until the last device has synced; then stop it with Ctrl-C.

## Starting over after a rehearsal

**Competition → Reset competition** puts the competition back to where it stood before any event was
judged: every score, mark, timing, adjustment and result is discarded, no ring keeps its place in the
running order, and the competition returns to setup. Rings, seats, layouts, the devices in their seats,
the roster, events and entries stay, so the hall does not have to be set up again. It asks for your
password before it acts, and does nothing until the server has found it right. The audit trail keeps
what was discarded, but the application has no way back: download the competition log file first (System
→ Backups → Complete backup) if the results may be wanted. Press **Start** in the header when judging is to
start.
