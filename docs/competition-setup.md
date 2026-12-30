# Competition setup guide

What to prepare before the devices arrive: the server machine, the network, the device power
settings, and the first start. The organizer runs the competition from the admin panel. The operator guides for the
day are [operator-guide.md](operator-guide.md), [head-judge-guide.md](head-judge-guide.md),
[judge-guide.md](judge-guide.md) and [timekeeper-guide.md](timekeeper-guide.md); backups and the replacement machine are in
[backup-and-swap.md](backup-and-swap.md); the public relay is in [relay-host.md](relay-host.md).

## The server machine

- **An ordinary laptop is enough** for 8 rings, 120 devices, 500 competitors and 2,000 entries.
  Use the package; nothing is installed system-wide and nothing is fetched from the internet.
- **Mains power, sleep disabled.** The program asks the operating system not to sleep while it runs
  (Windows, macOS and Linux with systemd), and the readiness check reports the request and whether the
  machine is on mains. Still set the power plan so that the machine never sleeps or hibernates on
  mains and the lid can be closed without sleeping: a sleeping server is a stopped competition.
- **Time.** Set the clock once; it does not have to be exact. Devices' clocks do not matter either:
  timing uses the server's monotonic clock.
- **Disk.** The competition location grows slowly (well under a megabyte per hour of judging); the
  readiness check warns below 2 GB free and fails below 512 MB. Put the backup location on a different
  disk or a USB drive.
- **Firewall.** Allow inbound connections to the server's port (default 8080) on the venue LAN
  profile. The public feed listener (default 8081) is only for relays; block it from everything else
  or bind it to the relay's interface with `-feed-listen <address>:8081`.
- **A shorter address.** `tpz serve -listen :80` serves on port 80, which nobody has to type: the
  address is shown as `http://192.168.1.20`. With `-tls` the port to choose is 443. Choose before any
  device is seated and start the server the same way every time: the port is part of the address that
  devices hold their identity under.

## The network

- **An organizer-controlled LAN** with device-to-device traffic allowed: your own router and access
  points, or the venue's wired network with a private VLAN. **Never venue guest Wi-Fi**: guest networks
  isolate clients from each other, and the tablets would not reach the server. The only part of the
  system that belongs on a public network is the relay's public side.
- **A fixed server address.** Browsers hold a device's identity per server address: if the
  address changes, every tablet must scan its seat code again. Either set a static address on the
  server machine or reserve its hardware address in the router's DHCP. The program warns at start-up
  when the address differs from the one the competition was last served on, and the readiness check
  fails on it, as it does while the machine does not have the address it gives out.
- **The right one of the machine's addresses.** A laptop with a VPN or virtual machines has several
  addresses, and tablets reach only the one on the venue's network. The *Addresses* card on the
  *Competition* page shows the one given out, in its QR code and in every seat's code, with the name of its
  network interface (*Wi-Fi*, *Ethernet*). If it is the wrong one, open *Other addresses* and press *Use this
  address* beside the right one. It acts at once and is kept for the next starts. Do it before seat codes
  are printed and devices seated: a device that opens the new address arrives as a new one.
- **Capacity.** A tablet's traffic is a heartbeat every 3 seconds and a few small messages per
  routine. Two or three access points for a hall of 120 devices is plenty; what matters is
  coverage at every judging table, not throughput.
- **Encryption is optional.** Over plain HTTP the browser withholds the wake lock, so tablets
  rely on their power settings (below). `tpz serve -tls` serves HTTPS with a self-signed certificate
  kept in the competition location; each device asks once whether to trust it, and then holds its
  screen awake itself. Choose one before the day and keep it: the address, including the scheme, is
  part of the devices' identity.
- **Tablets from an earlier competition.** A tablet last used at another competition served on the
  same address — the sample competition, or last month's — still holds that competition's identity.
  The server does not know it, so the tablet joins as a new device: it shows the join screen, or takes
  its seat at once when it opened a seat code. Nothing has to be cleared on the tablet.

## Devices

- **Any current browser works**; the baseline is the oldest of the competition's Chromebooks, on
  Chrome 88. Nothing is installed on devices.
- **Screen and sleep.** Where the browser offers no wake lock — every device on plain HTTP, and some
  tablets regardless — set the device so that the screen stays on while judging: screen timeout to
  the maximum or "never", sleep off while charging, and keep the tablet on its charger. The readiness
  check reports such a device as "kept awake by device settings" rather than failing it.
- **Charging.** Judge tablets should be on chargers; the readiness check warns under 50% while not
  charging and the health rating flags low battery. The display's TV or laptop should be on
  mains.
- **Language** is per device and survives reloads: a judging device chooses it on the home
  page, beside the rings and the seats, and the admin panel and the results page in their header. The public
  display's language is the organizer's setting.
- **One tab per device.** Two tabs of the same application on one device would hold the same identity
  and confuse the seat; close the extra tab.

## The displays

A display is a web page on a TV or on a laptop connected to one. It needs no sign-in and no seat.

1. In its browser open the server's address and, under *Display ring*, choose the ring, or **Venue board (all
   rings)** for one screen that shows every ring and the latest results in turn.
2. Make the browser full screen (F11 on Windows).
3. Set the machine never to sleep or turn its screen off, and keep it on mains: the page cannot keep the
   screen on.
4. Choose what the displays show on **Settings**, under *Display*.

A TV on a second output of your own laptop works too: **open display** on the ring's card on **Operations**
opens the page in a tab, to move to that screen. A display reconnects by itself after a lost connection or a
restart. What it shows during the day is in [operator-guide.md](operator-guide.md#the-displays).

## Trying it first

The package carries a sample competition — invented names, two rings, all three rulesets — and a
script that loads it into a location of its own and serves it: `.\sample.ps1` or `./sample.sh`.
[sample-competition.md](sample-competition.md) walks through a first routine, which needs only one
device. Nothing it does touches a real competition's location.

## First start

1. Unpack the package, which holds one folder called `tpz-v2`, and in that folder run `tpz serve` (on Windows, `tpz.exe serve`). In PowerShell type
   `.\tpz.exe` for `tpz` or `tpz.exe`, here and in every command of the guides. The terminal shows the
   address it gives out, the other addresses of the machine, and a scannable code for the first, and opens the
   admin panel in the machine's browser (`-no-open` starts without it).
2. If the browser did not open, open `<address>/admin` on the laptop. The first-start page asks for the organizer account's name
   and password; there is no default. To continue a competition from another machine, use *Or
   restore a backup* on the same page instead ([backup-and-swap.md](backup-and-swap.md)).

Then go through the sections below in order, from [Making the competition](#making-the-competition) to
[The readiness check](#the-readiness-check).

## Making the competition

Make it from a file or by hand, then set the rulesets and styles.

### From a file

Import a competition file, such as a converter's output ([competition-file.md](competition-file.md)), which makes the
competition. A host's spreadsheet is imported as CSV: see [From a spreadsheet](#from-a-spreadsheet). The import is on
the **Competition** page, under *Import Competition*.

1. Choose the file. It is checked and previewed as soon as it is chosen, a CSV once its columns are mapped; to correct
   one, edit it and choose it again.
2. Read the preview. Each record's changes are listed under *Changes*, which opens with a press.
3. Look for a misspelt label. The preview counts the competitors and events that have each new label, such as
   *Female (120), Male (131), mael (1)*: labels come from files alone, and one that was applied stays in the lists. One
   event or competitor is put right in its own card.
4. Press **Confirm import**. Nothing changes until then.

### From a spreadsheet

A CSV does not name the competition, so first import [basic-competition.yaml](../examples/basic-competition.yaml), as
under [By hand](#by-hand).

Save the sheet as a CSV file separated by commas, in UTF-8: in Excel, *CSV UTF-8 (Comma delimited)*. In another
encoding accented and Chinese names come out garbled. If *Map the columns* shows a single column, the file is
separated by semicolons: in the region settings of Windows set the *Decimal symbol* to a point and the *List
separator* to a comma, start Excel again and save the file anew.

The first row holds the column names. Each row below it enters one competitor in one event. These names are
recognised, in capitals or not:

| Field | Column names |
|---|---|
| First name | `First name`, `Firstname`, `Given name` |
| Last name | `Last name`, `Lastname`, `Surname`, `Family name` |
| Full name | `Name`, `Competitor`, `Athlete` |
| Bib / registration number | `Bib`, `Number`, `Registration`, `Reg`, `ID` |
| Team / school | `Team`, `School`, `Club` |
| Gender | `Gender`, `Sex` |
| Age group | `Age group`, `Age`, `Division` |
| Experience | `Experience`, `Level` |
| Contact | `Contact`, `Email`, `Phone` |
| Event | `Event`, `Category` |
| Ring | `Ring` |
| Style | `Style` |
| Declared difficulty | `Nandu`, `Declared`, `Difficulty` |

Choose the field of any other column yourself, or leave it ignored. Where two columns have the same field, only the
first is read: set the one you do not want to *(ignore)*. Then press **Make competition file** and go on with the
preview, step 2 of [From a file](#from-a-file). A row without a name or an event is listed and left out.

- **Events.** Rows with the same event name in a ring are one event. Where women and men, or two levels, are judged
  apart, the event name has to say so: `Advanced Changquan Female`.
- **Order.** Events run in the order in which they first appear, and competitors in the order of their rows.
- **Ring.** A ring column holds the rings' names, and a name the competition does not have makes a new ring. Without
  the column, every event goes to the ring typed below the columns.
- **Ruleset.** The one chosen below the columns is given to every event. For events of two rulesets make a CSV of each
  and import one after the other. The new events of the second go to the end of their ring: move them on **Events &
  rings**.
- **Style.** An event takes its style and its labels from its first row. A style is written as in
  [competition-file.md](competition-file.md#sections), in lower case.
- **Declared difficulty.** One cell holds all the sections, separated by semicolons. IWUF with difficulty has four,
  and an empty one keeps its place: `312A+324B 323B+1; 323A+3; 143B;`.

A corrected CSV can be imported again, and updates the same records. A competitor is recognised by the bib or, without
one, by name and team; an event by its ring and name. A changed event name or ring makes a new event: leave these as
they were in the file, and correct them in the event's own card after the last import. A changed team or bib may be
corrected in the file as well. The preview then says that the competitor resembles the one who is there: under
*Changes* choose **same record**, then press **Preview again**.

Two competitors of the same name and team are taken for one unless they have bibs. Rows with different names that are
taken for one competitor, event or ring are listed below the columns, as when a bib was typed twice.

### By hand

To build a competition by hand, import [basic-competition.yaml](../examples/basic-competition.yaml) from `examples/`
as [above](#from-a-file); it holds a name and the usual labels. Then add the rings, competitors and events on their
pages.

### Rulesets and styles

Give each event its ruleset and its style: the style picks the wording of the deduction codes, the codes a judge's
reference chart lists and the routine's time limits.

| Event | Style |
|---|---|
| Duilian (choreographed sparring) | `duilian` |
| Jiti (group) | `jiti` |
| Any other group routine | `group`, which lists every code and has no time limit |

These three are scored as events without difficulty: give them **IWUF 2024 without difficulty** (`iwuf-2024-ab`). The
ruleset with difficulty knows the styles too, but would score such a routine out of 8.0, with no difficulty declared.

A ruleset that is not shipped comes as a definition file ([ruleset-format.md](ruleset-format.md)). Add it before you
import a file whose events use it: on the **Competition** page, under *Rulesets*, open *Add definition*, choose the
file and press **Add definition**. A definition with mistakes is refused, and each is listed with its place. One that
was added stays as it is: a corrected definition needs a new version number.

### Getting ready

Until the competition is started, the **Competition** page lists what is left under *Getting ready* — competitors,
events with entries, seats and layouts, the join code, the backup location, devices in seats, the readiness check —
each step with its state and a link to the page where it is done. None of it is required: *Start* works at any time. A
**Planned start** entered above the list gives the events their estimated times.

## Settings

On the **Settings** page set:

- the backup location, on another disk than the competition's;
- the join code, if the hall is not controlled;
- under *Display*, what the scoreboards show: how long a result is held, the displays' language, and whether they list
  the judges' scores and in a random order, the rank, the running time, and live deduction and difficulty results while
  a routine is judged. How a display is opened is under [The displays](#the-displays).

Each card is saved with its own *Save*. The all-around options, if standings are wanted, are on the **Results** page.

## Seats and layouts

On the **Seats & layouts** page set each ring's judge seats and timekeeper seat, and check the panel layout proposed
for each ruleset the ring runs. Print or show the seat codes: each device joins by scanning its own.

A judge's name can be typed beside the seat. The head judge sees it with the judge's inputs, and it is recorded with
each input from then on: opening a competitor's row on **Results** shows it beside each score and checklist.
**Operations → Devices** shows it with the seat. The name belongs to the seat, so change it when another judge sits
down. The public sees the names only while *Show judges' inputs publicly* is on, under **Settings → Public results**.

## The readiness check

Run the **readiness check** (Operations → Readiness) and fix everything it fails.

## The organizer's password

To change it, open **Settings → Admin account** in the admin panel, give the current password
and the new one twice. Every other device signed in with the account is signed out and returns to the
sign-in page; the device that made the change stays signed in.

A password that is forgotten cannot be read back from anywhere. Set a new one on the server
machine, in a terminal opened in the installation's folder:

```
tpz passwd
```

It names the account, which helps when the name is what was forgotten, asks for the new password twice
without showing it, and signs out every device that was signed in as the organizer. The server can stay
running and no judge's device is affected. Give `-location <folder>` when the competition's folder is
not the one called `competition` beside the program. Anybody who can use the server machine can do
this, so the machine is what has to be kept from others, on the day and afterwards.

## The evening before

Do the setup with the real devices, seat every one, run one routine per ring, and leave the system
running overnight paused, as [rehearsal.md](rehearsal.md) describes. In the morning the devices
reconnect by themselves within seconds of being woken. After **Resume**, a notice says how much of the
readiness check does not pass, and **Readiness** in it opens the list.

## Updating the program

A fix or a new version arrives as the same kind of package the installation was made from: a small zip
named `tpz-<version>-windows-<arch>.zip`. The version is the release and a build number, such as
`v2.0.2-b101`; of two packages the one with the higher build number is the newer, and any build number
is newer than a version that ends in a date. Used as an **update package** it brings an existing
installation to that version, replaces only the files it lists, keeps the version the installation had, and
never touches the competition's data. There are two ways to apply it, and they do the same thing.

**From the admin panel, while the server runs.** On the server machine itself, in the
browser the program opened:

1. Open **About** and find **Software update**.
2. Choose the zip. The server verifies every file in it at once and shows the version and when it was
   built. A damaged package, one for another kind of machine, or one whose program could not open this
   competition is refused here, with the reason, and nothing has changed.
3. Press **Update and restart** and confirm. The server stops, installs the package and starts again in
   the same terminal window, on the same address. Every device shows *disconnected* for a short time,
   reconnects by itself and loads the new version; the rings are where they were.
4. The page comes back with the outcome: *updated*, or *put back* when the new version did not start,
   in which case the version from before is running again.

Do it between events when you can. If a routine is being judged in a ring the page names the ring and
asks a second time; nothing already entered is lost, but the ring waits while the server restarts.
The page offers this only on the server machine: from any other device it says so, because a session
overheard on the venue network must not be able to replace the program.

**With the server stopped.** An installation from before this feature existed takes its first update this way.

1. Stop the server with Ctrl-C in its terminal window.
2. Unpack the zip to a folder of its own, not where the installation's folder is: every version's zip holds a folder
   called `tpz-v2`, and unpacked beside an installation of that name it would write over the installation's files and
   leave nothing to go back to.
3. Run `update.bat` in the folder `tpz-v2` of the unpacked zip (on other systems,
   `./update.sh <installation folder>`). It asks for the installation's folder — the one holding `tpz.exe` — and
   offers it by itself when the zip was unpacked inside that folder. It refuses while the server is running.
4. Start the server as before.

If the competition's location is not the folder `competition` inside the installation, do not run `update.bat` in
step 3. Run the program in the unpacked folder directly, so that it knows where the competition is:

    tpz.exe update -location D:\competitions\spring-open C:\tpz

**Going back.** The version from before the last update is kept inside the installation, in the
folder `.update`. To put it back, stop the server and run in the installation's folder:

    tpz.exe update -rollback

**A new version may not open the competitions of an older one.** Each version reads one database format,
and an update that reads another than the installation's competition is stored in is refused. To start a new
competition with it, stop the server, move the folder `competition` somewhere safe and run `update.bat`. Keep
the zip of the old version with that folder: the old competition and its backups open with that version.

Do not copy an update over the installation by hand any more, and never replace or mirror the
installation folder: the competition's data lives inside it.

An installation made from one of the older, much larger packages also holds a Go toolchain and Node
(the folders `toolchain` and `tools`, and `src\web\node_modules`). Nothing the program does uses them.
An update leaves them where they are, and they can be deleted with the server stopped.
