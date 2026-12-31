# The sample competition

A competition to try the system with before a real one is set up. It is the competition file
[examples/sample-competition.yaml](../examples/sample-competition.yaml): invented names, two rings,
24 competitors, 9 events and 45 entries, using all three shipped rulesets.

| Ring | Judge seats | Events |
|---|---|---|
| Ring 1 | 10 | Advanced Changquan Male and Female — IWUF 2024 with difficulty, each entry with a declared difficulty sheet; Intermediate Taijiquan and Daoshu — IWUF 2024 without difficulty |
| Ring 2 | 5 | Beginner Changquan Youth and Adult, Broadsword, Staff, Nanquan — USWU ten-point; pairing is allowed except in Nanquan |

Beginners are entered in several events, so the all-around standings have something to rank. One
competitor has no age group and is listed there as unassigned.

## Loading it

From the package, one script loads the file into a location of its own, sets the seats and a
few settings, and starts the server. In PowerShell:

```powershell
.\sample.ps1
```

or in Git Bash or another POSIX shell:

```bash
./sample.sh
```

The location is the folder `sample-competition` beside the program; a real competition's location is
never touched. Stop the server before running the script again. Running the script again keeps the
results, and puts the file's records, the seats and the settings below back as they were. To start over,
stop the server and delete the folder. `sample.ps1 prepare` (or `./sample.sh prepare`) loads the
competition without starting the server.

The script is these commands, which also work from a source checkout:

```bash
tpz import  -location sample-competition examples/sample-competition.yaml
tpz seats   -location sample-competition -ring ring-1 -judges 10
tpz seats   -location sample-competition -ring ring-2 -judges 5
tpz setting -location sample-competition all_around true
tpz setting -location sample-competition all_around_count 3
tpz setting -location sample-competition all_around_minimum 2
tpz setting -location sample-competition public_results true
tpz setting -location sample-competition backup_interval_minutes 0
tpz serve   -location sample-competition
```

The settings turn the all-around on (best three scores, two needed to qualify) and make the results
page public, so that `/results` shows standings without signing in. The last one turns the scheduled
backups off, which would otherwise fill a folder `backups` beside the sample's; **Back up now** still works.

## A first walk through

1. The server opens `<address>/admin` in the server machine's browser when it starts (open it
   yourself if it was started with `-no-open`). Set the organizer account; there is no default
   password. The **Roster**, **Events & rings** and **Seats & layouts** pages show what was imported.
2. On the **Seats & layouts** page open the seat codes. Each device joins by scanning its seat's code or opening
   its link: a laptop for a ring's head judge, tablets or phones for the judges and the timekeeper.
   Open `<address>` and choose the ring under *Display ring* (or the *open display* link on the Operations page) on a screen for
   the ring's display.
3. **The quickest complete routine needs one device.** Take Ring 2's head judge seat — the ring's first
   competitor is called as you sit down — and enter each judge's score with *Enter on behalf*,
   then publish. The result appears on the ring's display, on `/results`, and in the standings
   on the organizer's Results page.
4. With five more devices in Ring 2's judge seats, the judges enter their own scores; try a pair with
   **Pair**, a correction with **Reopen**, and moving a device between seats from the Operations page.
5. Ring 1 needs judges' devices for the timed marks (A) and the difficulty checklist (C): those
   cannot be entered on a position's behalf. Ten devices show every input type; the layout proposed
   for ten seats is three A, four B and three C judges.

One browser profile is one device: its identity is kept per server address. To seat several devices
from one computer for a trial, use separate browser profiles or different browsers.

## As a starting point

The file is also a complete example of the competition file format
([competition-file.md](competition-file.md)): copy it, replace the records, and check the result with
`tpz check <file>` before importing it.
