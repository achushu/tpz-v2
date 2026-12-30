# Organizer's guide

Running the day from the organizer application.
Setup beforehand is in [competition-setup.md](competition-setup.md). This guide is written from the
system as built; it is revised after each rehearsal ([rehearsal.md](rehearsal.md)) with what the day
showed.

The organizer application runs on the laptop at `<address>/admin`; the server opens it in the
laptop's browser when it starts. Its pages are in the header;
the connection badge shows whether the server is reachable. Unlike the judging applications, it
disables its controls while offline and says so: an organizer change is never queued.

This guide and the others are on the application's **Guides** page, with a search over all of them. They can be
read there while the server is away too. What to do when something goes wrong is in
[troubleshooting.md](troubleshooting.md).

## Before the first routine

1. **Operations → Readiness.** Every item should pass. *Warn* on a seat means the device is
   degraded; *fail* means the seat is empty or its device is disconnected or failing. Each ring's
   *Display* item is judged the same way, except that a ring with no display connected is a *warn*,
   because it can be judged without one; the venue board does not count as a ring's display. A ring
   whose routines are all published passes, whatever its seats and display. The server items cover the
   store, the disk, the backup location, power and the address.
2. **Operations → Rings.** Each ring card shows the seats with their devices and ratings. Use
   **Ask "Ready?"** to have a ring's devices confirm; each judge taps once, and the seat shows *ready*.
3. **Settings → Backups.** Backups are taken every 15 minutes into a folder `backups` beside the
   competition's, which is on the same disk: choose a location on another one. Press **Back up now** once so
   that the first file exists.
4. **Settings → Judging → Auto-advance after publishing.** It is *on* unless you turn it off: each ring
   moves to its next entry 8 seconds after a publish (the delay is the setting below it), into the next
   event too, without the head judge pressing **Next**. Turn it *off* if head judges are to
   call every entry themselves.
5. **Settings → Judging → Seconds to undo a submitted score.** A judge's tablet holds a submitted score
   for this long, with an **Undo** button, before sending it: 2 seconds unless you change it,
   any whole number from 0 to 10, and 0 for no undo, so that **Submit** sends at once. It applies to
   every ring from the next score on. A score is not with the head judge until the time has run out,
   so a long time slows every routine by as much.
6. **Settings → Public results** if results are to be shown outside the venue: make results public,
   choose the name format and turn the feed on; under *Relay keys* below it issue a key for each relay.
7. **Best practice: keep a record on paper too.** Have somebody at each ring's table write down every
   published result: event, competitor, score. If the laptop is lost between two backups, it is what you
   re-enter from.
8. When the hall is ready, press **Start** at the top of the page (**Resume**, if it was left paused
   overnight). This starts the competition, not a routine's timer.

## During the day

- **Watch the Operations page.** The alert count is on its tab. An alert names the seat and ring and
  suggests the remedy: most often *put a standby device into the seat*. Dismiss the alerts you
  have dealt with: a dismissed alert leaves the list. One whose cause has gone is marked *cleared* and
  stays until you dismiss it. While the cause remains, a dismissed alert comes back.
- **Device actions** (Operations → Devices): identify (the device shows its label full-screen), send a
  message, reload the application, release the seat, move the device to a seat or a ring. The
  message is non-blocking on the judge's screen.

### Swapping a device

1. On the standby tablet open the server's address, choose the ring under *Judging ring* and press
   **Stand by for this ring**. Do this for the spares before the day starts.
2. On **Seats & layouts**, in the seat's row, choose the tablet under *Move a device here…*, leave *now*,
   and press **Move**. **Operations → Devices → Actions → Move to seat…** does the same. The seat moves,
   the new device shows its inputs so far, and the old one shows *This device was replaced*.
3. If the old device later comes back with inputs it never sent, they are reported, never applied.

A judge can also do it alone: open the seat's code on the spare tablet and confirm **Take over**. The
head judge's seat is protected: another device can take it only once the old one has been gone for two
minutes (**Settings**, *Head judge seat abandoned after*), unless you move it.

### A failing device mid-routine

- A **score** position: the head judge can enter the judge's score on the position's behalf, marked as
  such everywhere; or swap the device.
- A **marks or checklist** position: swap the device; until then the two remaining judges' agreement
  carries the panel, and the routine still completes.

### The displays

How a display is opened is in [competition-setup.md](competition-setup.md#the-displays). The ring's card on
**Operations** has the display's mode. Choose one and press **Set**:

| Mode | Shows |
|---|---|
| Live | The competitor on the floor, then each result as it is published, for the time set |
| Last result | The ring's latest published result, which stays until the next one |
| Standings | The standings of the event the ring is on |
| Blank / message | Only the names of the competition and the ring, with the message you type, if any: a break, a ceremony |

A mode stays until you change it, so set *Live* again afterwards. Changing it ends a result that is being
shown. The venue board has no mode of its own; a ring that is blank shows its message there.

### Day-of changes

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
into the other from its card. To bring back one who was merged or retired, tick **show retired / withdrawn** and
press **Reinstate** in their card; their withdrawn entries are reinstated one by one, and those a merge moved
stay with the other competitor. What is typed in the card is kept only with **Save**.

A change that touches a ring's current routine asks for confirmation and is told to
that ring's head judge. If the current competitor is withdrawn or goes to another ring, the head
judge's *Next* goes on from where the ring stood. Every change on these boards has an **Undo** in the
header, which puts what was moved back where it was; only a ruleset change that discarded inputs has
none. Undoing an addition removes what was added, or retires or withdraws it if it has been used since. Changes appear on the devices without any action by the judges.

An event's row on the board says how far it is: upcoming, on the floor, how many of its results are
published, or done. It also shows when the event is estimated to start and how long it takes, and each ring
when it finishes, so that a move shows at once whether it balances the rings. Before the day, enter a
**Planned start** under *Getting ready* on the *Competition* page to see times; a ring that starts at another
hour is given its own on its card, and clearing that gives it the competition's again. Once the competition is
started, only the rings' can be changed. Without a planned start the page shows only how long each event
and ring takes, until the competition starts. A ring that has begun, or whose planned start has passed, is
counted from now.

The estimates start from typical times for the ruleset and level and follow each event's own pace as it runs.
They cannot foresee a pause between events: enter every **break** you plan on the ring's card on
**Operations**, not only lunch, or the ring will finish later than it says.

Two things are marked in orange, on the event's row and on the entry's in its card:

- **passed, not published**: the ring has gone past the entry, because the competitor was absent, was entered
  late in an event already passed, or had their result reopened. *Next* does not come to it again: move
  the entry or its event behind the ring's place, withdraw it, or have the head judge choose it in the event
  order. The ring's card on **Operations** lists them too.
- **due in two rings**: the competitor's estimated times in two rings overlap or leave less than ten minutes
  between. The entry's row names the other ring, event and time.

A wrong **declared difficulty** is yours to correct, on the **Events & rings** page: open the event,
press **⋮** on the competitor's row and choose **Edit nandu**, which is there only where the ruleset has
difficulty. The head judge sees the declaration but cannot change it. Correcting it for a routine on the
floor discards the checklists given against the old one, after a warning, and tells the head judge.

### A corrected roster from the host

Import the corrected file on the **Competition** page. The preview shows what changes, record by record
under *Changes*; routines with inputs are shown as conflicts and skipped; nothing changes until you confirm. Resemblances (same
normalised name, different key) are yours to resolve; they are never merged automatically.

The file's order is followed: an event the file has at another place in its ring, or an entry at
another place in its event, is moved there and shown as an *order* change. The event a ring is on is
not moved by an import; it is shown as a conflict, to move on the **Events & rings** board or by importing
again once the ring has moved on. Events and entries that are missing from the file are left as
they are: retire or withdraw them on the **Events & rings** board.

### Changing a ring's judges or ruleset

Nothing has to be done when a ring goes from one ruleset to another. The judges' positions change on their
screens as the ring moves to the event, and a judge the ruleset has no position for reads *Standing by*: of
ten judges, five score a USWU event. A ring needs at least 7 judge seats for IWUF with difficulty, and 4 for
IWUF without difficulty or USWU.

To add or remove seats, change **Judge seats** on **Seats & layouts** and check the layouts below it. A seat a
device holds must be released before it can be removed.

### Pause and resume

**Pause**, in the header of every page, at lunch and overnight: health is still recorded but no alerts are raised for devices that
sleep or drop. After **Start** or **Resume**, a notice at the bottom of the page says how much of the readiness
check does not pass, and **Readiness** in it opens the list.

### Backups and a crashed server

Backups run on the schedule without pausing anything; **Back up now** before a risky change. If the
server program stops, start it again over the same location: every ring returns to its state and the
devices reconnect by themselves. If the machine is lost, follow
[backup-and-swap.md](backup-and-swap.md).

### A fix arrives during the competition

A new version comes as a package, a small zip of the same kind the installation was made from. On the server machine, **About → Software
update**: choose the zip, read which version it is, then **Update and restart**. The
server installs it and restarts by itself in under a minute; the devices reconnect and load the new
version on their own, and every ring is where it was. Pick a moment between routines: the page names
any ring where one is being judged and asks again. If the new version does not start, the one from
before is put back and runs again, and the page says so.
[competition-setup.md](competition-setup.md#updating-the-program) has the rest, including how to go
back.

## Results

- **Results → Standings** shows each event's standings as published, with ties marked and the
  tie-break values shown. A tie the ruleset cannot break is resolved here, with the order and a
  reason, and is recorded as manual. Where an event's ruleset has deduction codes, a
  **Deduction codes** column lists the codes that counted against each competitor's result; point at
  a code for its panel and amount. Only the organizer sees it: the public results never list them.
- **All-around** needs the labels its groups use (age group and gender by default) on every
  competitor; those without are listed as unassigned. Count, qualifying minimum, grouping and
  counted events are on the tab.
- **Exports**: CSV per event or for the competition, with judges' inputs and adjustments in the
  detailed export; the all-around CSV; the printable page at `<address>/results`.
- **Audit**: the trail for a routine, event, ring or seat, shown as soon as it is chosen and
  exportable; *how was this calculated* on any published result. A standings row, opened, has
  a link to its routine's trail.
- **Everything is saved card by card**, the same way on every page: what you change in a card, chosen or
  typed, waits for the card's *Save*. Until then the card has a dashed orange border and none of it is in
  force; *Discard* puts it back. A message at the bottom of the screen says that it was saved, or why not. If
  somebody else changes what you are editing, your change is kept and the message gives the other value. The page
  asks before you leave a card that is not saved.
- **The settings of the whole competition** are on the *Settings* page. The competition's
  planned start is under *Getting ready* on the *Competition* page, a ring's on its card on *Events & rings*, and
  the timing estimates and the all-around are on *Timing* and *Results*.
- **What waits for you** is counted on the tabs: open alerts on *Operations*, ties to resolve on
  *Results*, seats to configure on *Seats & layouts*.

## The relay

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
what was discarded, but the application has no way back: download the competition log file first (Settings
→ Backups → Complete backup) if the results may be wanted. Press **Start** in the header when judging is to
start.
