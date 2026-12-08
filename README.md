# Ten Point Zero

Ten Point Zero (TPZ) is a judging and ring-management system for wushu taolu competitions. One program
runs on a laptop at the venue and serves browser applications to the judges' tablets, the head judges'
laptops and the scoreboard screens over the venue's own network. It needs no internet connection, no
separately installed database and nothing installed on the devices.

This is version 2: a complete rewrite of the system incorporting over a decade of wushu competition hosting experience

- [Ten Point Zero](#ten-point-zero)
  - [Is it right for your competition?](#is-it-right-for-your-competition)
    - [What it does](#what-it-does)
    - [What it needs](#what-it-needs)
    - [What it does not do](#what-it-does-not-do)
    - [Status](#status)
  - [Trying it](#trying-it)
  - [Installing it at a venue](#installing-it-at-a-venue)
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
text. The install packages built so far are for 64-bit Windows. The program is pure Go with support for
Linux and macOS in the code, but those platforms have not had the same use.

## Trying it

The sample competition has two rings, 24 competitors and 45 entries, and uses all three
rulesets. One device is enough to take a routine from call to published result. All names are fictional and any similarity to actual persons is purely coincidental.

From an install package, run `.\sample.ps1` (PowerShell) or `./sample.sh`. From a source checkout, build
the program first ([Building from source](#building-from-source)) and then run the commands listed in
[docs/sample-competition.md](docs/sample-competition.md), which also walks through a first routine.

## Installing it at a venue

The system is delivered as an **install package**: a folder, or a zip of it, holding `tpz.exe`, the
guides, the examples and the sample scripts. Nothing is installed system-wide and nothing is fetched
from the internet.

1. Unpack the package to a folder on the server machine's main disk, not a network share.
2. Run `tpz.exe serve`. It creates the competition's folder beside the program, prints the address that
   devices open, with a scannable code, and opens the organizer application in the browser. If the
   machine's firewall asks, allow the program to accept connections on the venue's network (port 8080
   unless you choose another): the devices cannot reach the server otherwise.
3. Set the organizer account on the first-start page. There is no default password.
4. Follow [docs/competition-setup.md](docs/competition-setup.md) for the rest: creating or importing the
   competition, seating the devices and running the readiness check.

`install.ps1` and `install.sh` in the package check that the program runs and print the start
instructions. They change nothing on the machine. `manifest.json` lists every file with its SHA-256.

A machine that already has a full package takes an **update package**, a much smaller zip without the
toolchain. Stop the server, unpack the update and copy its contents over the existing folder. Copy over
it; do not replace the folder, because the competition's data lives there.

The guides for the day are the [organizer's guide](docs/operator-guide.md), the
[head judge's guide](docs/head-judge-guide.md) and the [timekeeper's guide](docs/timekeeper-guide.md).
[docs/backup-and-swap.md](docs/backup-and-swap.md) covers backups and moving to a replacement machine,
and [docs/relay-host.md](docs/relay-host.md) covers the public results relay.

## Building from source

### What you need

- **Go 1.26** or later.
- **Node.js** to build the client applications. The project expects a portable copy in `tools/node`,
  which is not kept in the repository; a Node on the `PATH` works as well. Development has used Node 26.
- **Google Chrome**, only for the browser scenarios.

A full install package also carries the Go toolchain, the Go modules and Node, so a machine that has one
can build with no internet access: run `. .\env.ps1` (or `. ./env.sh`) in the package folder and build
from its `src` folder.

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
go test -short ./...     # leaves out the crash, soak and packaging tests
go test ./...            # everything

cd web
node_modules/.bin/tsc --noEmit -p tsconfig.json
node_modules/.bin/playwright test -c e2e/playwright.config.ts   # runs tools/tpz.exe in the installed Chrome
```

The race detector (`go test -race`) is the only thing that needs cgo and a C compiler.

### Packaging

```sh
go run ./tools/package -zip          # a full install package in dist/
dist\make-update.bat                 # an update package (Windows)
```

The packager empties its output folder before it writes, so use `make-update.bat` for an update rather
than running the packager over a full package's folder.

After adding, removing or updating a dependency, run `go run ./tools/notices` to rewrite
`THIRD-PARTY-NOTICES.txt`. With `-check` it reports whether the file is out of date.

## Documentation

| For | Read |
|---|---|
| Preparing the machine, network and devices | [competition-setup.md](docs/competition-setup.md) |
| A first look with the sample competition | [sample-competition.md](docs/sample-competition.md) |
| The evening-before rehearsal | [rehearsal.md](docs/rehearsal.md) |
| Running the day | [operator-guide.md](docs/operator-guide.md), [head-judge-guide.md](docs/head-judge-guide.md), [timekeeper-guide.md](docs/timekeeper-guide.md) |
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
