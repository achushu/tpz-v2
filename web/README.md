# Client applications

The browser applications (design §2.8, stack.md S5): TypeScript on Preact, bundled by esbuild to ES2020
for the Chrome 88 baseline (D16), one bundle per application, embedded in the server binary from `dist/`
by `embed.go`.

| Path | Bundle | What it is |
|---|---|---|
| `apps/device` | `device.js` | Home page at `/` (a ring to judge at, a ring's display or the venue board, the results page, the admin panel), a ring's seats, judge app (score entry, timed marks, difficulty confirmation by the seat's panel position) and timekeeper app, chosen by the seat the device holds now |
| `apps/head` | `head.js` | Head judge application |
| `apps/display` | `display.js` | Ring display at `/display/<ring id>`; the venue board at `/display/venue` |
| `apps/organizer` | `organizer.js` | Organizer application at `/admin`, its pages in groups (20.13): the competition's own page with the steps of getting ready, the import with the CSV mapping and the rulesets, roster, events and rings, seats and layouts; operations with each ring's estimates and breaks, timing statistics; results (tie resolution, all-around configuration), audit; and Settings (the competition's name and theme, the join code, judging, the displays, compression, public results and the relay keys, backups and exports, health thresholds, the account), Guides (the user guides of `docs/`, with a search) and About (the version, the software update, the licence). What is edited is saved card by card (20.19) |
| `apps/results` | `results.js` | Results application at `/results`: standings, all-around, CSV exports, print; the organizer's live copy with a session, the public copy when results are public; in relay mode the same page polls the relay's copy and shows when it was last updated |
| `shared/` | — | Device controller, header and notice area, dialog, keypad, timer, the time graph of timed marks (the head judge's and a judge's own), home page and join screen, the competition's theme, text catalogs, ruleset access, the results tables shared by the results application and the organizer's results page |
| `guides.mjs` | `guides.json` | The converter of the user guides in `docs/`, run by `build.mjs`: a new file there is given its group in it. It stops the build at a link that leads nowhere or to the internet, at two places with one anchor and at HTML in the text. A heading's anchor is the one a link in `docs/` names |
| `sync/` | — | The shared sync module (design §6) |
| `text/` | — | Text catalogs, English and Chinese (20.5) |
| `e2e/` | — | Playwright scenarios through the installed Chrome |

## Tooling

Nothing here runs on the venue machine: the server embeds the built bundles. Building and testing need
Node, which is not installed system-wide; a portable copy lives in `tools/node` at the repository root
(downloaded from nodejs.org and checked against its published checksum). From this directory:

    export PATH="$PWD/../tools/node:$PATH"     # Git Bash; PowerShell: $env:PATH = "$PWD\..\tools\node;$env:PATH"
    npm install                                # once: preact, typescript, esbuild, marked, @playwright/test
    node build.mjs                             # writes dist/; `node build.mjs --watch` rebuilds on change
    node_modules/.bin/tsc --noEmit -p tsconfig.json
    go build -o ../tools/tpz.exe ../cmd/tpz    # the binary the scenarios run
    node_modules/.bin/playwright test -c e2e/playwright.config.ts   # scenario.spec.ts (ring), organizer.spec.ts,
                                                                    # moved.spec.ts, update.spec.ts (the program's update)
                                                                    # and csv.spec.ts (the CSV import's file and keys, and its column
                                                                    # names in the setup guide; no browser);
                                                                    # guides.spec.ts (the converter without a browser, and the page)
    go test ./web                              # text catalogs complete and agreeing; bundles and styles within Chrome 88 (task 49)

`go generate ./web` runs the build when Node is on the path. The scenarios use the installed Chrome
(`channel: 'chrome'`), so no browser download is needed.

## Conventions

- Every user-visible string is a key in `text/en.json` and `text/zh.json`, read through `t()`.
- Controls carry `data-testid` attributes; the scenarios drive the applications through them.
- No browser API or CSS feature newer than Chrome 88 without a guard or a fallback (20.9, D16); the
  wake lock is used only where offered.
