# Competition setup guide

What to prepare before the devices arrive: the server machine, the network, the device power
settings, and the first start (Requirement 1, 20.7, 22.3, C3; task 52). The operator guides for the
day are [operator-guide.md](operator-guide.md), [head-judge-guide.md](head-judge-guide.md) and
[timekeeper-guide.md](timekeeper-guide.md); backups and the replacement machine are in
[backup-and-swap.md](backup-and-swap.md); the public relay is in [relay-host.md](relay-host.md).

## The server machine

- **An ordinary laptop is enough** for 8 rings, 120 devices, 500 competitors and 2,000 entries
  (22.1). Use the install package ([README](../tools/package/main.go) in the package); nothing is
  installed system-wide and nothing is fetched from the internet (1.5).
- **Mains power, sleep disabled.** The program asks the operating system not to sleep while it runs
  (Windows, macOS and Linux with systemd), and the readiness check reports the request and whether the
  machine is on mains. Still set the power plan so that the machine never sleeps or hibernates on
  mains and the lid can be closed without sleeping: a sleeping server is a stopped competition (22.3).
- **Time.** Set the clock once; it does not have to be exact. Devices' clocks do not matter either:
  timing uses the server's monotonic clock (design §6.4).
- **Disk.** The competition location grows slowly (well under a megabyte per hour of judging); the
  readiness check warns below the day's expected free space. Put the backup location on a different
  disk or a USB drive (17.5).
- **Firewall.** Allow inbound connections to the server's port (default 8080) on the venue LAN
  profile. The public feed listener (default 8081) is only for relays; block it from everything else
  or bind it to the relay's interface with `-feed-listen <address>:8081`.

## The network (C3)

- **An organizer-controlled LAN** with device-to-device traffic allowed: your own router and access
  points, or the venue's wired network with a private VLAN. **Never venue guest Wi-Fi**: guest networks
  isolate clients from each other, and the tablets would not reach the server. The only part of the
  system that belongs on a public network is the relay's public side (Requirement 25).
- **A fixed server address (1.3).** Browsers hold a device's identity per server address (4.6): if the
  address changes, every tablet must scan its seat code again. Either set a static address on the
  server machine or reserve its hardware address in the router's DHCP. The program warns at start-up
  when the address differs from the one the competition was last served on, and the readiness check
  fails on it.
- **Capacity.** A tablet's traffic is a heartbeat every 3 seconds and a few small messages per
  routine (19.9). Two or three access points for a hall of 120 devices is plenty; what matters is
  coverage at every judging table, not throughput.
- **Encryption is optional (21.5).** Over plain HTTP the browser withholds the wake lock, so tablets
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
  Chrome 88 (D16). Nothing is installed on devices (C2).
- **Screen and sleep.** Where the browser offers no wake lock — every device on plain HTTP, and some
  tablets regardless — set the device so that the screen stays on while judging: screen timeout to
  the maximum or "never", sleep off while charging, and keep the tablet on its charger. The readiness
  check reports such a device as "kept awake by device settings" rather than failing it (20.7).
- **Charging.** Judge tablets should be on chargers; the readiness check warns under 50% while not
  charging and the health rating flags low battery (19.4). The display's TV or laptop should be on
  mains.
- **Language** is per device, from the switch in the header, and survives reloads (20.5). The public
  display's language is the organizer's setting.
- **One tab per device.** Two tabs of the same application on one device would hold the same identity
  and confuse the seat; close the extra tab.

## Trying it first

The package carries a sample competition — invented names, two rings, all three rulesets — and a
script that loads it into a location of its own and serves it: `.\sample.ps1` or `./sample.sh`.
[sample-competition.md](sample-competition.md) walks through a first routine, which needs only one
device. Nothing it does touches a real competition's location.

## First start

1. Unpack the install package and run `tpz serve` (on Windows, `tpz.exe serve`). The terminal shows the
   address, the other addresses of the machine, and a scannable code for the first, and opens the
   organizer application in the machine's browser (`-no-open` starts without it).
2. If the browser did not open, open `<address>/organizer` on the laptop. The first-start page asks for the organizer account's name
   and password; there is no default (21.3). To continue a competition from another machine, use *Or
   restore a backup* on the same page instead ([backup-and-swap.md](backup-and-swap.md)).
3. Create the competition: name, theme, rings; or import a competition file — the host's spreadsheet
   through the CSV mapping, or a converter's output ([competition-file.md](competition-file.md)).
4. On the **Setup** page set the backup location and interval, the join code if the hall is not
   controlled, the display time and language, and the all-around options if standings are wanted.
5. On the **Rings** page set each ring's judge seats and timekeeper seat, and check the panel layout
   proposed for each ruleset the ring runs. Print or show the seat codes: each device joins by scanning
   its own (4.7).
6. Run the **readiness check** (Operations → Readiness) and fix everything it fails.

## The evening before

Do the setup with the real devices, seat every one, run one routine per ring, and leave the system
running overnight paused, as [rehearsal.md](rehearsal.md) describes. In the morning the devices
reconnect by themselves within seconds of being woken (22.6); the readiness check runs itself when the
competition is resumed.
