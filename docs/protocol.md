# Synchronisation protocol

How clients talk to the server (design §6, stack.md S4). One WebSocket per device at `/ws`, JSON text
messages, one ordered writer per connection on the server. The semantics here are what the shared client
sync module (`web/sync/sync.ts`) and the test clients implement; the transport is the detail.

The server agrees to per-message compression (`permessage-deflate` with no context kept between
messages) with a client that offers it, as every browser does: a view is JSON and the large ones cross
the network at about a tenth of their size. Messages under 512 bytes go as they are. The organizer can
turn it off on **Settings → Compression** (the setting `compress_websocket`); a connection keeps what it
agreed when it was made, so the setting takes effect as each device next connects.

## Connection and identity

The first message is `hello`. Three kinds of client:

| Client | hello | What the server resolves |
|---|---|---|
| Device (judge, head judge, timekeeper tablet) | `{"type":"hello","device":{"id","secret"}}`, or no `device` the first time | The seat the device holds now, or "device without a seat". A new device is registered (`device.register` in the log) and issued an identity it keeps in IndexedDB per server address (4.6, 1.3). An unknown id or wrong secret is never taken for the device it names: the connection is registered as a new device without a seat, and the `welcome` carries a fresh identity with its `secret`. A client that presented an identity and receives a secret replaces what it held, drops its queued commands and forgets its remembered seat, since they belong to another competition served on this address; it then takes a seat as any new device does (4.7). |
| Organizer | `{"type":"hello","session":"<token>"}` | The signed-in user. Tokens come from `POST /api/login` and end with `POST /api/logout` (21.4). |
| Display | `{"type":"hello","display":"<ring id>"}` | Read-only, no identity (14.1). |

The answer is `welcome`: `{"type":"welcome","device":{...},"actor":{"kind","id"},"seat","ring","server":{run,mono,wall},"run"}`.
Notices that waited for the device follow at once (19.7).

A device's seat is resolved again for every command and view, so a seat move by the organizer (4.5), a
handover (4.9) or a new layout at an event change (4.4) takes effect with no action on the device
(20.10).

## Commands and answers

```json
{"type":"command","id":"<client unique>","kind":"score.submit","target":"<entry id>","payload":{...}}
{"type":"answer","answer":{"id":"...","accepted":true,"seq":1234,"details":{"target":"<id>"}}}
{"type":"answer","answer":{"id":"...","accepted":false,"code":"stale","field":"result","message":"...","details":{...}}}
```

Every command is answered exactly once (16.5). An accepted answer's `details.target` is the target as
logged: for a create, the identifier the server assigned, which clients never choose themselves. The same `id` always gets the same answer and has no
further effect (16.6), so the client resends its queue with the same ids after a reconnect (16.7).
Rejection codes: `malformed`, `unknown-kind`, `not-entitled`, `internal` from the handler;
`password-needed` from the gateway for `competition.reset`, which is taken by `POST /api/reset` alone (21.9);
`invalid`, `not-found`, `duplicate`, `in-use`, `wrong-state`, `needs-confirmation`, `ruleset`, `stale`
from the domain. `details` carries what the client needs to act: a publish confirmation's competitor,
result and problems; a layout's problems; the holder of a seat.

Commands that could be ambiguous on retry name their routine and expected state (`expect` on cursor
moves, `state`/`result` on publish), so a stale retry is rejected rather than applied elsewhere (16.7).

The timer's commands come from the head judge's or the timekeeper's seat (6.1–6.4): `timer.start`
and `timer.stop` with `entry` and `at`, the tap's instant in server time, and `timer.reset` with
`entry` and `confirm`. A start of one routine of a pair starts the other too, unless that one has been
timed already or is published (23.6). A start or a stop that finds the timer already started or stopped is `stale`,
and its `details` carry the timer as it stands. `timer.stop` with `again: true` is a stop pressed on
a timer the device showed as stopped: it replaces the stop instant where its own is the later, and is
`stale` where it is not. `adjustment.add` takes `value` with a `reason`, or a `code` alone, or — for
a time deduction (6.7) — `value` with `time`, `{"which":"over"|"under","seconds":"3.2"}`, from which
the server writes the reason, "Time: over by 3.2 s". A `code` added from a judge's mark on the time
graph comes with `mark`, the mark's `id` in `mark_timelines` (11.3): it is refused with `not-found` where the
routine has no such mark, `stale` where the mark has another code by now, and `wrong-state` where it
was added already.

## Views

```json
{"type":"subscribe","views":["ring","join"]}
{"type":"view","view":"ring","revision":1,"snapshot":true,"data":{...}}
{"type":"view","view":"ring","revision":2,"data":{...}}
{"type":"snapshot","view":"ring"}
```

A view is complete state for one purpose, computed on the server after every commit for the connections
the commit can have touched — a ring command, seat command or routine input refreshes that ring's
devices and display, a competition-wide change those of every ring (22.2). A ring command that changes the
event, and so carries out the seat moves that waited for it (4.5), refreshes the rings of those seats too.
The organizer's, public and venue connections are refreshed apart from the rings, for any change and at the
heartbeat tick, within about a second; changes in between share a refresh. The answer to an organizer's
accepted command waits for it, two seconds at most, so the view of the change comes first. A view is
filtered by the viewer's entitlement: a judge's `ring` view carries its own inputs only; the head judge's and the
organizer's carry everything, with each seat's connection state (11.10). Views: `ring` (the seat's
ring; the organizer may name one as `ring:<id>`), `display:<ring id>`, `ops` (organizer only), `join`,
and `me` (a device's own status: its seat and ring now, whether it stands by for a ring, and whether it
was replaced in a seat it held, 4.8-4.10, 20.10), and `manage` (organizer only: every record including
retired and withdrawn ones, with seats, layouts, breaks, the cursor, each entry's state and inputs, and
the loaded rulesets; an entry names its competitor by identifier, and the record is in `competitors`
once; the boards are built from it), `results` (event standings with the ruleset's
tie-breaks applied, shared ranks marked tied, manual resolutions, unranked entries, the all-around
standings, each ring's events with their status and the competitors on the floor, and recent results;
the organizer's copy carries tie-break values, on-behalf marks and the public settings, the public copy
is filtered to 25.2–25.4 with names formatted on the server and is empty (`available: false`) until the
organizer makes results public, 15.4, 15.7, 24.8) and `venue` (the venue-wide display: every active
ring's current state and last result, and the venue's recent results, 14.7).

A hello may say `{"type":"hello","public":true}`: the public results application, with no identity and no
seat, which may subscribe to `results` only (and `venue`). A display may say hello for `"display":"venue"`
and subscribe to `venue`. A device application subscribes to `me` and `join`
until it holds a seat, then to `me` and `ring`, and in a judge's seat to `judged` as well; the seat the
device holds now decides what the page renders, with no action on the device.

`judged` is for a judge's seat alone: the published routines of the events on the floor as the seat's
panel position judged them (7.12), `{"events":[{"id","name","results":[{"entry","competitor","own",
"result","diff","published"}]}]}`, each event's oldest first. The numbers are text at the places they are
shown with. `own` is absent where the position gave no score, `result` where the ruleset does not show it
to judges, and `diff` without both. `events` is empty for a panel that gives no scores and while the event
has no result; a routine under review is left out. A device that asks for it without a judge's seat, as one
does whose seat changed while it was away, is sent nothing and no error. It is not sent for a routine's inputs, timing or
adjustments, none of which can change it.

The judge's `ring` view carries its panel with the range or code table name (7.1, 8.2), the scoring
hint for the event's labels (7.7), the declared elements for a checklist position (9.1) and, after a
publish, the comparison of its own score with the published panel result (7.8): `last_published`, with
`own`, `component`, `diff`, the first less the second with its sign, and `places`, the decimal places the
component is shown with. It is absent for a judge whose panel under that routine's event gave no scores,
and `diff` is absent while the routine is under review. Where that routine was half of a pair and its partner is
published too, `last_partner` is the same for the partner, and both carry `floor` (23.5). Each current
routine carries `last_to_submit` when every other position of the judge's panel has submitted and the
judge's has not (7.13), a checklist by having every element marked, and `reopened_panel` when the judge's input was reopened with the whole panel
and not alone (7.14; the server keeps this in memory, as it does the asks to reopen). A checklist position
sends `checklist.mark` (`element`, the index on the declared sheet, and `outcome`: `confirmed`,
`failed` or `""` for not set) as each element is marked, and `checklist.submit` when the judge is done
(9.2, 9.3); its inputs carry the marks the judge may still change as `ChecklistDrafts`, apart from the
`Checklists` that *Submit* locked. A seat of the head judge's view is `submitted` once every element is marked. Each mark counts at once: a position counts by its checklist in `Checklists` while that is
there and not `reopened`, and otherwise by the one in `ChecklistDrafts`. Where the ruleset makes connections depend on techniques, each element of `declaration`
that is a connection lists as `fails_with` the indexes of the techniques immediately before and after
it in its combination: a judge who fails one of them thereby fails the connection (9.2, D3). The
checklist in progress holds what the judge set, so the application shows such a connection as failed
from `fails_with`; `checklist.submit` records it as failed, whatever was set on it, and the submitted
`Checklists` carry it so. A timed-marks position's routine carries `mark_timelines` with one time line,
the judge's own time graph (8.10): its panel, the panel's `positions`, `timed` and `stop` as the head
judge has them, and its own `marks` alone, each with its `offset` in nanoseconds from the timer's
start, or from the judge's own earliest mark while the routine is not timed; `deductions` is empty,
since which deductions stand depends on the other positions' marks. The head judge's carries
every panel and every position's checklist in progress (11.15), each timed-marks panel's time line
with every position's marks and the deductions that stand (11.14), each with its `code`, its `value`
and `marks`, the ids of the marks that matched for it, in time order: a deduction is drawn from its
first and its last, and which marks they are is never worked out by a client. Under `head_judge` are the
panel's deductions the head judge made by code (11.3), each with its `id`, `code`, `value` and, while the
mark it was added from is there with that code, `mark`. It also carries the adjustment increment and
whether pairing is open; the head judge's `panel.reopen` of a timed-marks position, or of the whole
panel, withdraws its *Done* and leaves its marks (8.8, 11.8). Once a position has given *Done*
(`marks.done`), its `mark.add`, `mark.code` and `mark.remove` are refused with `wrong-state` until
that reopen (8.3), and `marks.done` itself is refused with `wrong-state` while the routine's timer is
running (8.8). Every ring view carries `score_undo_ms`, how long a judge's device holds a submitted
score before sending `score.submit` (7.10; 0 for not at all), and each current routine carries
`reopen_asks`, the positions whose judges ask for a reopen (7.11): all of them for the head judge
and the organizer, and for a judge its own position alone. While the ring is about to advance by
itself, the head judge's and the organizer's ring view also carry `advance`, `{"at": <instant>}`:
the server-time instant at which the ring calls its next entry (5.12). It is the ring runtime's,
not the log's, and the view is sent again when an advance is armed. The head judge's, the
timekeeper's and the organizer's routine carries `timed_by` beside its `timer`: who started it and,
once it is stopped, who stopped it (`start`, `stop`), each as a seat's `kind` and, for a judge, its
`number`, or `{"kind":"organizer"}` (6.1); the timer itself names them by seat id. The head judge's and
the organizer's routine also carries `time_deductions`: the adjustments that are time deductions
(6.7), each with the adjustment's `id`, its `value`, `which` (`over` or `under`) and `seconds`. The display's carries the result
queue with each result's publish time, the last result, the standings and the organizer's mode (14.3-14.5).
The queue holds what can still have to be shown: results whose time was over when a later one was
published are not in it.
Each result carries the `ruleset` it was published under, by which it is shown, its `deductions` in the order they occurred in the routine, the head judge's
after them, and its `adjustments`; its judges' `scores`, of every score panel, where the organizer
has them listed, each `{panel, value}` with no position and `dropped` when the panel's rule left it
out of its mean, in a random order unless the organizer has them in panel order; and its `rank`
(with `tied`) where the rank is shown. Each entry in `current` carries its `timer` only when the organizer has the display show
the running time, and `live` only when live results are on: `deductions`, the deductions that stand
so far, and `elements`, the declared elements in performance order, each with its `section`,
`combination`, `code`, `class` and, once decided, its `outcome` (`confirmed` or `failed`) (14.10,
14.11). What a setting turns off is not in the view.

Revisions are per connection and per view, consecutive. A client that receives a revision other than the
next one discards it and requests a snapshot (16.2), which is always answered. They go out in order, and a
later revision never carries an older state than an earlier one. Updates are full snapshots (S4). The display works
out what to show from the result queue and the server time, so a result is never cut short by the ring
moving on (14.3, D24).

## Clock and heartbeat

```json
{"type":"heartbeat","t":<client monotonic ns>,"figures":{...}}
{"type":"clock","t":<echoed>,"server":{"run":"...","mono":<ns>,"wall":"2026-11-07T09:00:00.000000000Z"}}
```

The client keeps the sample with the least round trip as its anchor and estimates server time as anchor
server time plus its own monotonic time elapsed (design §6.4). An anchor stands for a minute at most: the
next sample then replaces it whatever its round trip, since the device's timer and the server's do not run
at quite the same rate and an old anchor is wrong by what they have parted. Its wall clock is never used. Every timed
input carries the estimated server time and the uncertainty (half the round trip). A client without an
estimate — after loading, after a gap, after a reconnect — refuses to time until it has one (6.6,
22.7). Timed marks alone carry on through a network gap: the client keeps the anchor it had, stamps
each mark from it, and sends the marks when the connection returns (8.1); it has no anchor to keep
after loading or after the device may have slept. A `run` other than the anchor's means the server restarted; the anchor is replaced.

A heartbeat not answered before the next is due puts only the clock in doubt. The client sets its anchor
aside, shows "not ready" until an answer comes, and asks for nothing again: the connection delivers in
order, and a view that was lost shows as a gap in its revisions (16.2). After three heartbeats in a row
with no answer it takes the connection for dead, though it may still read as open, and connects again
with the delays of any reconnect. A page that becomes visible again may have slept through anything: it
discards the anchor and subscribes again, for fresh snapshots (design §6.8).

The figures are design §6.5's: unacknowledged commands, queued inputs, applied revisions, reconnects and
reloads since the last heartbeat (each load of the page counts once), time since load, errors, wall offset and jump, application version,
visibility, wake lock, battery; browser, OS and screen on the first. The server measures the round trip
itself with a WebSocket ping and rates the device (19.3).

## Notices

```json
{"type":"notice","notice":{"id":1,"kind":"message","text":"...","created":"..."}}
```

Kinds: `message`, `identify`, `reload`, `ready` (19.7, 19.13), and `replaced`, which the server sends
to a device whose seat another device took (4.9, 4.10): the one blocking screen a judge ever sees (20.8).
The organizer sends them as `{"type":"notice","to":"<device>","kind":"message","text":"..."}`; a device
answers Ready with `{"type":"notice","kind":"ready"}` to the organizer's request (`POST
/api/ops/ready/{ring}`, 19.13); a device whose queued command was rejected on resend
reports it with `{"type":"notice","kind":"rejected","text":"..."}`, which reaches the ring's head judge
as a message (16.8). A judge whose input is submitted asks the head judge to reopen it with
`{"type":"notice","kind":"reopen-ask","text":"<entry>"}` (7.11): the server keeps the ask in memory,
not in the log, lists the position in the routine's `reopen_asks` and sends the ring its view again;
it sends no notice, the head judge's application marking the position from the view. An ask from a
seat with nothing submitted for that routine, or for a routine that is not current or is published, is
ignored. A seat has one ask for a routine, so a judge of a pair may ask for both routines. An ask ends
with the `panel.reopen`, `panel.clear` or `publish` that answers it, with a `competition.reset`, or
when the ring moves on. A confirmed organizer change to a ring's current routine (an entry withdrawn,
moved or reordered; the current event's ruleset, style, ring, order or status) reaches the head judge
the same way (13.4): the command's logged payload carries `affects_ring`. Notices never take focus on a
judge device (20.8).

The server also sends `reload` by itself, right after the welcome, to a client whose `hello` names
another application version than the server serves: after the program was updated, that is how every
device comes to run the new version's application (1.9, design §6.7). Each device — and for organizer,
display and public connections each host — is told once per run of the server.

## Errors

`{"type":"error","message":"..."}` means this connection sent something the server could not use. It
affects no other connection (16.11). A connection that cannot keep up with its outbound queue is closed.

## HTTP endpoints

| Endpoint | Purpose |
|---|---|
| `GET /api/join` | Rings and seats for the join screen (4.7) |
| `GET /api/first-start`, `POST /api/first-start` | Whether the organizer credential is set; set it (21.3) |
| `POST /api/restore` (body: a competition log file) | Restores the file into this server's location at first start only — no organizer account and no log entries yet (17.6, 2.12); 409 otherwise. The state is rebuilt from the file's log and checked before the empty store is replaced; the health history comes with it |
| `GET /api/address`, `GET /api/address.png` | The `address` clients open, the server version, and the address as a scannable code (1.3) |
| `GET /api/addresses` (session) | The machine's `addresses` as they are now, the one given out first: each with its `address`, the name of its `interface`, whether it is the `main` one, given out, and whether the machine has it now (`here`) (1.3) |
| `POST /api/address` (session; body `{"address"}`) | Gives out another of the machine's addresses, at once and at the next starts (1.3). Answers as `GET /api/addresses`; 400 for an address the machine does not have |
| `POST /api/login`, `POST /api/logout` | Organizer sessions (21.4). A sign-in answers 401 for a wrong name or password and 409 before the credential is set. After five sign-ins in a row from one host that did not succeed it answers 429 with `Retry-After`, without looking at the password, until half a minute has passed since the last of them |
| `POST /api/password` (session; body `{"current", "password"}`) | Sets a new password for the signed-in organizer's account (21.8). 403 when the current password is wrong, 400 when the new one is shorter than 8 characters, and 429 with `Retry-After` after five wrong ones in a row from one host, counted with its sign-ins. The answer's `ended` is how many other sessions of the account ended; their connections are closed, and the session that asked stays. There is no endpoint that sets a password without the current one: that is `tpz passwd` on the server machine |
| `POST /api/reset` (session; body `{"id", "password"}`) | Resets the competition (13.10) for the signed-in organizer who gives the account's password (21.9): the server checks it and issues `competition.reset` as that organizer with the identifier given, so the same request sent again resets once (16.6). 403 when the password is wrong, with nothing reset; 429 with `Retry-After` after five wrong passwords in a row from one host, counted with its sign-ins; 409 with the reason when the reset itself is refused. The command is not accepted over the WebSocket |
| `GET /api/time` | The server's current stamp |
| `GET /api/ruleset/{id}/{version}` | A ruleset definition without its examples: code tables with names per language, panels, declared content, presentation (8.2, 20.5) |
| `/`, `/join`, `/judge`, `/timekeeper` | The device application: the home page (a ring to judge at, a ring's display or the venue board, the results page, the admin panel) for a device with no seat, then judge or timekeeper by the seat held |
| `/head` | The head judge application |
| `/display` | The rings to choose from, each linking to its display, and the venue board |
| `/display/{ring id}` | A ring's display |
| `/text/{lang}.json` | The text catalog (20.5) |
| `/admin` | The organizer application |

Every page and file of the applications is answered with `Cache-Control: no-cache` and an `ETag` made
from its content: a browser asks each time whether what it holds is current, so that an update reaches
it, and is answered 304 with no body while it is. To a browser that sends `Accept-Encoding: gzip` the
pages, bundles, stylesheet and text catalogs are sent as gzip, compressed once when first asked for
(the setting `compress_files`, on unless the organizer turns it off).

### Organizer endpoints

All need the session token as `Authorization: Bearer <token>` (21.1) and answer JSON unless noted.

| Endpoint | Purpose |
|---|---|
| `GET /api/session` | The signed-in user |
| `GET /api/seat-code/{seat}` | The seat's scannable code as PNG (4.7); `?format=text` gives the URL it encodes. It carries the join code where one is set (4.14) |
| `POST /api/import/preview` `{source, options}` | The import preview (2.4): items with action create / change / skip / conflict / error, field changes, reasons, resemblances, and `first: true` when the competition has no ring, competitor, event or entry yet (the organizer application then counts the creates by record type instead of listing them); `new_labels` gives, for each category, the values new to the competition's lists as `[{value, records}]`, with how many competitors and events of the file have each; `options` = `{Resolutions: {"<kind>/<key>": "same"\|"different"}, ContinueWithErrors, Source}` |
| `POST /api/import/apply` `{source, id, options}` | Applies the preview as one batch, all or none (2.4, 2.6); `id` makes a retried confirmation apply once |
| `POST /api/check` `{source}` | Validates a file against the open competition without importing (2.14): problems with record, key, path, line and message (2.5). What several records refer to and is not there (a ruleset, ring, competitor, event, style or label) is one problem with the message alone |
| `GET /api/export/competition-file` | The setup as a competition file (2.12) |
| `GET /api/export/log` | The whole competition as a competition log file, zip (2.12, 17.5) |
| `GET /api/backup`, `POST /api/backup` `[{location}]` | The backup schedule's status — configuration, last backup, last error, next due, files kept, and `default_location`, the folder used while none is set — and a backup on demand into the configured location or the folder given (17.5). A backup's record carries `warning` when a part of the devices folder could not be copied into it; the competition is whole in the file. While one is written the status has `running` and `running_since`; after scheduled backups have failed it has `failures`, how many in a row, and `next_due` is when the next is tried |
| `GET /api/folders?path=` | The folders inside one of the server's, given by its full path, to choose the backup location from (17.5): `path`, `parent`, `top` (nothing is above it) and `folders` with their `name` and `path`. Without a path, the drives on Windows and the root elsewhere. Hidden folders are left out; 400 with the reason for a folder that cannot be read |
| `GET /api/update` | Whether this program can be updated from here: `available` (it runs from an installation), `local` (the request comes from the server machine), the `version` serving, the `previous` version kept, and the outcome of the `last` update — `updated`, `rolled-back` or `failed`, with `from`, `to`, `at` and a `detail` (1.9, 1.10) |
| `POST /api/update/package` (body: an update package's zip) | Keeps the package in the installation, verifies every file against its manifest and answers with the preview: `digest` (the zip's SHA-256), `from` and `to` with their build times, `added`, `replaced`, `removed`, `older`, `store_format`, the rings `judging`, and `refused` with the reason when it cannot be applied. A package that fails a check is discarded with 400 (1.8). Only from the server machine: 403 otherwise (21.7); 409 when the program does not run from an installation |
| `POST /api/update/apply` `{digest, confirm_judging}` | Applies the package waiting, when `digest` names it: answers `{restarting, from, to}` and then the server stops, installs the package and starts the new version (design §14). 409 with `code: "judging"` and the rings while a routine is being judged, unless `confirm_judging` is set (1.9); 409 when the package is refused or is not the one shown; 403 from another machine (21.7) |
| `GET /api/rulesets`, `POST /api/rulesets` `{source}` | The loaded versions; add a definition, refused with its problems (3.3, 3.4) |
| `GET /api/ops/readiness` | The readiness report, venue and per ring (19.11) |
| `GET`/`PUT /api/ops/thresholds` | The health thresholds (19.3); what `PUT` leaves out stays as it is, and the whole is checked. A change is kept in the competition location across restarts |
| `POST /api/ops/alerts/{id}/dismiss` | Dismiss an alert (19.5) |
| `GET /api/ops/history/{device}?since=` | A device's health history (19.8) |
| `POST /api/ops/ready/{ring}` | The Ready? request to a ring (19.13) |
| `GET /api/audit?routine=\|event=\|ring=\|seat=[&format=csv]` | The audit trail (18.2) |
| `GET /api/audit/result/{entry}/{seq}` | How a published result was calculated: its record and the inputs logged before it (18.3) |
| `GET /api/timing`, `GET /api/timing.csv?per=routine\|summary` | The timing page and its CSV exports (26) |
| `GET /api/results/deductions` | `{entries}`: by entry id, the `deductions` and `adjustments` that counted against each ranked entry's result, as the ring's display lists them (14.3); an entry with none is left out, as is a result under review. The organizer's alone whatever the public settings (15.8) |
| `GET /api/feed/keys`, `POST /api/feed/keys` `{name}`, `POST /api/feed/keys/{id}/revoke` | Relay keys (25.5): list with each relay's last fetch and revisions behind (25.14); issue one (the key is in the answer once); revoke |

### Results endpoints

Open to a signed-in organizer, and to anyone when the organizer has made results public (15.7); the
routine detail and `detail=1` need the show-inputs setting for the public (25.3).

| Endpoint | Purpose |
|---|---|
| `GET /api/results` | The results view as JSON |
| `GET /api/results.csv[?event=<id>][&detail=1]` | Standings per event or for the whole competition as CSV; `detail=1` adds each routine's inputs with on-behalf marks, components, adjustments with reasons, duration and ruleset version (15.5, 15.6) |
| `GET /api/all-around.csv` | The all-around standings (24.8) |
| `GET /api/results/routine/{entry}` | One routine's inputs by position, adjustments, duration and result history (15.6, 11.9) |

### The public feed

Served on its own listener (`tpz serve -feed-listen <addr>`, default `:8081`; 25.6), `GET /feed` with the
relay key as `Authorization: Bearer <key>` (or `?key=`) and `?revision=<n>` for the revision the relay
holds. Answers: 401 without a valid key; 404 while the public feed is off; 429 beyond one request a
second per key (burst five); 304 when the revision named is current (25.7); else the feed document: the
public results view with `format: "tpz-feed"`, `format_version: 1`, `revision` and `generated`, carrying
nothing outside 25.2–25.4. Every fetch updates the relay's record; a relay that has not fetched for 15 s
while the feed is on and the competition is not paused raises an alert (25.14).

The `revision` is the log's sequence number at which the document's content last changed, and
`generated` the time it was built then. A command that changes nothing the public sees (a judge's score
before it is published, a seat, a setting) leaves both as they were, so a relay that holds the revision is
answered 304 and its viewers download nothing. The revision never goes down; after the server restarts
the document is built again under the log's current sequence number. The header `X-Feed-Revision`
carries the revision with every answer. The relay's record for the operations view is of the log's
sequence number at its last fetch, so "revisions behind" counts what the log has taken since.

The document is sent as gzip to a relay that sends `Accept-Encoding: gzip`, compressed once for each
revision. The header `X-Feed-Compression` (`on` or `off`) with every 200 and 304 is the organizer's
setting `compress_relay`: `off` sends the feed as it is and tells the relay to send its own answers as
they are. It is the one thing beside the feed that a relay is told (25.11); a relay that is told
nothing compresses.

In relay mode (`tpz relay`) the program serves `GET /relay/state?revision=<n>` (304 when unchanged, else
the copy with `revision`, `fetched`, `contact`, `stale`), `GET /relay/status`, the results page at `/`
and `/results`, and that page's files; every other path is 404 (25.9). The state is sent as gzip to a
viewer that takes it, put together and compressed once for all the viewers that ask while the copy and
its freshness stand, and the page's files are served as the server serves them (`ETag`, gzip).

Organizer commands over the WebSocket beyond Phase 5's: `competitor.merge`, `competitor.unmerge`,
`ring.break`, `ring.break.remove`, `display.mode`, the record commands of design §7, and organizer notices
(`identify`, `message`, `reload`) to a device. `ring.delete`, `event.delete`, `competitor.delete` and
`entry.delete`, each with the record's `id`, remove a record that nothing uses, which is how an addition is
undone (13.9); one that is used is refused with `in-use`.
