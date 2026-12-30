# Ten Point Zero

Ten Point Zero (TPZ) is a judging and ring-management system for wushu taolu competitions. One program
runs on a laptop at the venue and serves browser applications to the judges' tablets, the head judges'
laptops and the scoreboard screens over the venue's own network. It needs no internet connection, no
separately installed database and nothing installed on the devices.

This is version 2: a complete rewrite of the system incorporting over a decade of wushu competition hosting experience.

- [Ten Point Zero](#ten-point-zero)
  - [Is it right for your competition?](#is-it-right-for-your-competition)
    - [What it does](#what-it-does)
    - [What it needs](#what-it-needs)
    - [What it does not do](#what-it-does-not-do)
    - [Status](#status)
  - [Trying it](#trying-it)
  - [Installing it at a venue](#installing-it-at-a-venue)
  - [Updating an installation](#updating-an-installation)
    - [While the server runs](#while-the-server-runs)
    - [With the server stopped](#with-the-server-stopped)
    - [Going back](#going-back)
  - [Building from source](#building-from-source)
    - [What you need](#what-you-need)
    - [Building](#building)
    - [Testing](#testing)
    - [Packaging](#packaging)
  - [Documentation](#documentation)
  - [Licence](#licence)

## Is it right for your competition?

### What it does

- **Runs each ring.** The head judge calls competitors, the timekeeper times the routine, judges enter
  scores on their own devices, and the server calculates and publishes the result to the ring's display.
- **Copes with the day.** The roster, events, running order, rings and judge seating can all change
  while the competition runs. A published result can be reopened and corrected, and every change is kept
  in an audit trail.
- **Survives poor hardware.** A device joins a seat by scanning a code, and any device can take over any
  seat, mid-routine if need be. A device that drops off the network catches up by itself when it
  returns. The organizer sees every device's battery, connection and health, and a readiness check
  reports what needs fixing before the first routine.
- **Loses nothing.** Every accepted action is written to disk before it is acknowledged. Backups run on
  a schedule, and a backup restores the whole competition onto a replacement machine.
- **Scores by rules held as data.** Three rulesets are shipped: IWUF 2024 with difficulty, IWUF 2024
  without difficulty, and USWU ten-point. Different events in one competition can use different
  rulesets, and a further ruleset is a definition file rather than a change to the program.
- **Produces results.** Rankings for each event, all-around standings, tie resolution, CSV export and
  print. Results can be made public on a page that attendees open, served from a separate relay machine
  so that the public never touches the judging network.
- **Takes your entry list.** A roster is imported from a spreadsheet saved as CSV, or from a
  [competition file](docs/competition-file.md) written by a converter from your registration system.
- **English and Chinese interface**, chosen on each device.

Paired routines (two competitors on the floor and judged at once) are supported for simple events.

### What it needs

- **One ordinary laptop** as the server. That is enough for 8 rings, 120 devices, 500 competitors and
  2,000 entries.
- **A network you control**: your own router and access points, or a private wired network. Venue guest
  Wi-Fi will not work, because it stops devices from reaching each other.
- **Any device with a current browser** for each judge, timekeeper and head judge, and a screen for each
  ring's display. The oldest browser supported is Chrome 88, so old Chromebooks and tablets are usable.

[docs/competition-setup.md](docs/competition-setup.md) covers the machine, the network and the devices
in detail.

### What it does not do

Registration, payments, scheduling, medal tallies and certificates are outside its scope, as are sparring
and other head-to-head formats, remote judging, and running a competition over the internet.

### Status

Ten Point Zero has been used to run the 20th University Wushu Games hosted by the Terpwushu Club at the University of Maryland, College Park. Two things have still to be checked: the default
thresholds at which the organizer is warned about a device's health, which a full rehearsal with a
venue's devices will settle, and a run on a Chrome 88 Chromebook together with a review of the Chinese
text. The packages built so far are for 64-bit Windows. The program is pure Go with support for
Linux and macOS in the code, but those platforms have not had the same use.

## Trying it

The sample competition has two rings, 24 competitors and 45 entries, and uses all three
rulesets. One device is enough to take a routine from call to published result. All names are fictional and any similarity to actual persons is purely coincidental.

From a package, run `.\sample.ps1` (PowerShell) or `./sample.sh`. From a source checkout, build
the program first ([Building from source](#building-from-source)) and then run the commands listed in
[docs/sample-competition.md](docs/sample-competition.md), which also walks through a first routine.

## Installing it at a venue

The system is delivered as one **package**: a folder, or a zip of it, holding `tpz.exe`,
the guides, the examples, the scripts and the source (`src.zip`). Nothing is installed system-wide and
nothing is fetched from the internet. The same package installs the system on a machine that has none
and updates a machine that has one.

1. Unpack the package to a folder on the server machine's main disk, not a network share. The zip is
   named for its version, `tpz-<version>-windows-<arch>.zip`, and holds one folder, `tpz-v2`, with
   everything in it.
2. Run `tpz.exe serve`. In PowerShell type `.\tpz.exe` for `tpz` or `tpz.exe`, here and in every command
   of the guides. The program creates the competition's folder beside itself, prints the address that
   devices open, with a scannable code, and opens the organizer application in the browser. If the
   machine's firewall asks, allow the program to accept connections on the venue's network (port 8080
   unless you choose another): the devices cannot reach the server otherwise.
3. Set the organizer account on the first-start page. There is no default password. It is changed on
   the Settings page; one that is forgotten is set again on the server machine with `tpz.exe passwd`.
4. Follow [docs/competition-setup.md](docs/competition-setup.md) for the rest: importing the
   competition, seating the devices and running the readiness check.

`install.ps1` and `install.sh` in the package check that the program runs and print the start
instructions. They change nothing on the machine. `manifest.json` lists every file with its SHA-256.

The guides for the day are the [organizer's guide](docs/operator-guide.md), the
[head judge's guide](docs/head-judge-guide.md), the [judge's guide](docs/judge-guide.md) and the
[timekeeper's guide](docs/timekeeper-guide.md). The admin panel has them too, on its *Guides* page.
[docs/backup-and-swap.md](docs/backup-and-swap.md) covers backups and moving to a replacement machine,
and [docs/relay-host.md](docs/relay-host.md) covers the public results relay.

## Updating an installation

A machine that already has an installation takes the package of a newer version as its update. Do not
unpack it over the installation: every version's zip holds a folder called `tpz-v2`, so unpacked where
the installation's folder is, it would write over the installation's files and keep nothing to go back
to. Applied in either of the two ways below, it replaces only the files it lists, keeps the version the
installation had, and leaves the competition's data alone.

### While the server runs

Do this on the server machine's own browser. Other devices are refused, so that a session overheard on
the venue's network cannot replace the program.

1. In the organizer application, open **About** and find **Software update**.
2. Choose the package's zip. The server verifies every file at once and shows the version and when it was
   built. A damaged package, one for another kind of machine, or one whose program could not open this
   competition is refused here, and nothing has changed.
3. Press **Update and restart** and confirm. The server installs the package and starts again in the
   same terminal window, on the same address. The devices show *disconnected* for a moment, reconnect
   and load the new version by themselves, and every ring is where it was.
4. The page comes back with the outcome: *updated*, or *put back* when the new version did not start,
   in which case the version from before is running again.

Pick a moment between events. If a routine is being judged, the page names the ring and asks a second
time; nothing already entered is lost, but the ring waits while the server restarts.

### With the server stopped

1. Stop the server (Ctrl-C in its terminal window).
2. Unpack the zip to a folder of its own, away from the installation's, and run `update.bat` in its
   `tpz-v2` folder (on other systems,
   `./update.sh <installation folder>`).
3. Give it the installation's folder, the one holding `tpz.exe`, when it asks.
4. Start the server as before.

If the competition is not in the folder `competition` inside the installation, run the
program from the unpacked folder instead, so that it knows where the competition is:

```
tpz.exe update -location D:\competitions\spring-open C:\tpz
```

### Going back

The version from before the last update is kept inside the installation, in the folder `.update`. To put
it back, stop the server and run this in the installation's folder:

```
tpz.exe update -rollback
```

[docs/competition-setup.md](docs/competition-setup.md#updating-the-program) has the rest, including what
to do when a new version cannot open the competitions of the old one.

## Building from source

### What you need

- **Go 1.26.12** or later. An older Go (1.21 or later) downloads it by itself on the first build.
- **Node.js** to build the client applications. The project expects a portable copy in `tools/node`,
  which is not kept in the repository; a Node on the `PATH` works as well. Development has used Node 26.
- **Google Chrome**, only for the browser scenarios.

A package carries the source it was built from in `src.zip`, with the client applications already built,
and nothing to build with: a venue machine runs the program and does not build it. To build from a
package, unpack `src.zip` in a copy of the package's folder on a development machine.

### Building

The server embeds the built client applications, so build those first. `go build` fails while `web/dist`
does not exist.

```sh
cd web
npm install          # once
node build.mjs       # writes web/dist
cd ..
go build -o tools/tpz.exe ./cmd/tpz
```

A change to the client is not in the program until both steps have run again. The output is named
`tools/tpz.exe` on every platform, because the browser scenarios run it by that name.

### Testing

```sh
go vet ./...
go test -short ./...     # leaves out the crash, overnight and packaging tests too
go test ./...            # everything but the load tests

cd web
node_modules/.bin/tsc --noEmit -p tsconfig.json
node_modules/.bin/playwright test -c e2e/playwright.config.ts   # runs tools/tpz.exe in the installed Chrome
```

The load tests, a venue day with 120 devices and 2,000 entries and a relay with 500 viewers, are skipped
unless `TPZ_LOAD` is set. They are for a release candidate, on a machine doing nothing else, because what
they measure depends on it (PowerShell: `$env:TPZ_LOAD = "1"` first, and remove it afterwards):

```sh
TPZ_LOAD=1 go test -count=1 -p 1 -timeout 60m ./internal/gateway ./internal/relay -run "TestCapacityDay|TestRelayServesFiveHundredViewers"
```

They take about six minutes. The venue day has its devices judge the end of the first event and the end
of the last, and writes the results between straight to the store. `TPZ_LOAD=full` has them judge every
routine, which takes about half an hour, for a major release.

The race detector (`go test -race`) is the only thing that needs cgo and a C compiler.

The linter is golangci-lint 2.16.0, with its settings in [.golangci.yml](.golangci.yml). One built with an
older Go than the module's refuses to run, so build it with this one, into `tools`:

```sh
GOTOOLCHAIN=go1.26.12 GOBIN="$PWD/tools" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
tools/golangci-lint run ./...
```

GitHub Actions runs the type checks, the linter, the Go tests without the load tests and the browser
scenarios for each push to `dev` or `main` and for each pull request ([.github/workflows/ci.yml](.github/workflows/ci.yml)).

### Packaging

```sh
dist\make-package.bat                # builds the client, then the package and its zip in dist\ (Windows)
go run ./tools/package -zip          # the same, with web/dist as it stands
                                     # either takes the next build number: commit tools/package/BUILD
```

There is one package, and it carries no toolchain: it is the installation for a new machine and the
update for an existing one. The packager empties its output folder before it writes. As an update the
package applies itself: from the organizer application's About page on a running server, or with
`update.bat` (`tpz update <installation>`) on a stopped one. [internal/update](internal/update/update.go) exchanges the files and
keeps the previous version; [cmd/tpz/update.go](cmd/tpz/update.go) adds what concerns the competition
and the hand-over from the running server to the new version.

After adding, removing or updating a dependency, run `go run ./tools/notices` to rewrite
`THIRD-PARTY-NOTICES.txt`. With `-check` it reports whether the file is out of date.

## Documentation

| For | Read |
|---|---|
| Preparing the machine, network and devices | [competition-setup.md](docs/competition-setup.md) |
| A first look with the sample competition | [sample-competition.md](docs/sample-competition.md) |
| The evening-before rehearsal | [rehearsal.md](docs/rehearsal.md) |
| Running the day | [operator-guide.md](docs/operator-guide.md), [head-judge-guide.md](docs/head-judge-guide.md), [judge-guide.md](docs/judge-guide.md), [timekeeper-guide.md](docs/timekeeper-guide.md) |
| When something goes wrong on the day | [troubleshooting.md](docs/troubleshooting.md) |
| Backups, restore and a replacement machine | [backup-and-swap.md](docs/backup-and-swap.md) |
| Public results on a relay | [relay-host.md](docs/relay-host.md) |
| Preparing an entry list | [competition-file.md](docs/competition-file.md), [converters.md](docs/converters.md) |
| Writing a ruleset | [ruleset-format.md](docs/ruleset-format.md) |
| Writing another client | [protocol.md](docs/protocol.md) |

## Licence

Copyright © 2026 Allen Chung.

Ten Point Zero is free software: you may redistribute it and modify it under the terms of the GNU
General Public License, version 3, as published by the Free Software Foundation. It is distributed in
the hope that it will be useful, but without any warranty. The full terms are in [LICENSE](LICENSE).

The program contains third-party software under other licences.
[THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt) lists each one with its terms, and both files are
carried in every install and update package.
