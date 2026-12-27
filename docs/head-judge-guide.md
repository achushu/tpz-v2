# Head judge's guide

Running a ring from the head judge application (task 52; Requirements 5, 6, 9, 11, 12, 23). The
application runs on the ring's laptop at the address on the head judge seat's code; scanning the code
or opening its link takes the seat (4.7). The organizer's guide is [operator-guide.md](operator-guide.md).

## The screen

The header shows the ring, the seat, the current event and competitor, and at the right the connection
badge and **Leave**. Hovering the badge shows this device's id and the last ping to the server. Leave
frees the seat after one confirmation and returns to the join screen, where another seat — and the
language — can be chosen; everything the seat entered stays with the seat. The main area shows the
current routine — both routines for a pair, each under its competitor's name — as three panels in a
row: **Timer**, **Result** (the calculated result with its components), and a panel with **Publish** above
**Explain score**, which opens how the result is made up in a dialog over the page (**Close**, Esc or
a tap outside it closes it). Until every panel has a score the result
reads `--`, and a panel without one reads 0 among the components (`A: 5 B: 0 C: 0`). Below them are every input as it arrives,
a score panel's heading showing the spread between its highest and lowest score, and the publish
control again; either **Publish** opens the same confirmation, and once the routine is published
**Reopen** stands in its place. The running order is at the side under **Event order**, numbered down the list, with each routine's state;
it follows the current competitor when the ring moves on. A withdrawn competitor stays in the list, greyed out
with its name struck through, so that the numbers still agree with an order printed earlier; the row cannot be chosen
and the ring passes over it (5.13). When a routine is published and the ring is about to move on by itself, the line under **Previous** and **Next**
counts down: *Next competitor in 8 seconds.*, or *Next event in 8 seconds.*
after the last routine of an event (5.12);
press **Next**, **Previous** or a row first and the move is yours. Tick **Hide completed events**, under **Previous** and **Next**, to leave out the events whose every routine is published, with their competitors (5.11); the
list says how many it leaves out, the rows that stay keep their numbers, and the choice is kept on
this device. When the competitor on the floor changes the page returns to its top (20.11).

Every dialog — a confirmation, the explanation, a score entered on a position's behalf, the publish
confirmation — closes without doing anything at a click outside it or Esc (20.4). A notice that only
tells of a change, such as the judges whose panel positions changed at an event boundary, goes by
itself after ten seconds; a message from the organizer, a warning and an error stay until dismissed
(20.8).

## A routine (5, 6, 11)

1. When you take the head judge seat of a ring that has not started, its first entry is called for you
   (5.10): you sit down to the first competitor. **Next** calls the next unpublished entry in running
   order (5.3), crossing into the next event when this one is done (5.7). Every device follows.
   **Previous** and the running order let you go to any entry, including one already published.
   Leaving a routine that is not published asks once if anything was given for it or its timer was
   started, and keeps all of it; a competitor who did not appear is passed without a question (5.4).
2. **Timing.** The timekeeper starts and stops the timer; you can too, and so can both at once (6.1).
   In the **Timer** panel the button at the right is **Start**, and **Stop** from the start on. It
   stays **Stop** once the timer is stopped: press it again and the time is taken again, from the
   same start to that press, which is how a stop pressed too early is put right (6.4). **Reset**,
   at the left, discards the timing after one confirmation and brings **Start** back.
   Where the ruleset has time limits for the event, the panel names them beside its title and,
   once the timer is stopped, says *Over by …*, *Under by …* or *Within the limits* under the
   time (6.7), in seconds: at 1:35.8 against a limit of 1:35 it says *Over by 0.8s*. The timekeeper's screen says neither.
   Timed marks do not depend on the timer (8.1).
3. **Inputs arrive** position by position. A score position shows its value; a position that has not
   finished is named. A difficulty panel is a **matrix** (11.15): a column for each declared movement
   and connection, in the order of the sheet, and a row for each judge, with ✓ where the judge
   confirmed the element and ✗ where the judge failed it. Each comes in as the judge marks it and
   counts at once (9.2): the difficulty score starts at 0 and rises as elements are confirmed by two
   judges. An element not marked yet is empty, and the row reads *Waiting* until there is none. The
   judge's **Submit** changes nothing in the matrix or the score: it locks the marks, and **Reopen**
   appears. Each
   row has that position's **Reopen** at the right of the judge's name, as on the time graph. Above the matrix the declared difficulty reads as it
   was declared, sections separated by a bar: `Nandu: 312A+324B 323B+1 | 323A+3 | 143B`. A marks panel is a **time graph** (11.14)
   with one line for each judge, headed by the position, its seat, whether its device is connected
   and *Done* when the judge has finished (8.8). On the line an empty
   circle is a mark without a code yet and a filled circle carries its code above it, stepped upwards
   where marks crowd together; a pair of thin, faint vertical bars stands at the first and last matched marks of
   each deduction the panel agreed on. Click a mark to deduct its code yourself (step 6); a mark you
   added is a ring with a dot in it. Time runs from the timer's start, or from the first mark when
   the routine is not being timed. Above the graph, under the panel's title, the codes of the matched deductions are listed in order.
   A judge who has given *Done* has **Reopen** on the line, and **Reopen panel A** beside the title
   does the same for every judge of the panel: *Done* is withdrawn, the marks and codes stay and can
   be changed again, and the judge is told to check them and submit again (8.8). A judge cannot give
   *Done* while the routine's timer is running: the judge's **Submit** reads *Submit after the
   routine* until the timer is stopped or reset.
4. **Your own score** is optional and counts on the ruleset's head judge panel (11.11).
5. **Entering a score on a position's behalf** (11.9): for a score position whose device has failed,
   **Enter on behalf** takes the number the judge shows you on paper. It is marked as entered on behalf,
   everywhere, with your seat and the position; on your screen it reads *From head judge*. The
   digits are all you type — the decimal point is placed for you (7.9) — and the **×** at the top
   right of the dialog, a click outside it or Esc closes it without entering anything. Once
   the position has a score its button is **Reopen**: reopen it, and **Enter on behalf** is back for
   the corrected number.
6. **Deductions and adjustments** (11.3, 11.4, 6.7). There are three inputs. A deduction by code
   and a time deduction each become a badge where they were added, whose **×** takes them off
   again; anything else is listed under **Adjustments**, where **Remove** does. All of it can be
   taken off until you publish.
   - **Reference**, the sidebar at the right of the screen, explains whatever you last clicked. Click a
     mark on the time graph to read its code's name and the other judges' marks within three seconds of
     it, each with the code its judge used: the comparison to make before you
     correct a code. Click a code in the list of matched deductions for the marks that matched for it,
     one of your own deductions for its code, a column heading of the difficulty matrix or a
     combination after *Nandu:* for the movement's name and grade. It changes only when you
     click, never because a judge marks, and **Back** or Escape empties it. With **Add deduction** or
     an adjustment's reason in use it lists your own codes, under *Choreography*, and the event's
     A codes, follows what you type and shows a complete code on a card; you
     still type the code, a click on a row fills nothing. **Hide reference** puts it away, and on a
     narrow screen it is hidden until you open it and then takes the whole screen. The A judges have
     the same sidebar, **Codes**, with the codes for the event.
   - **A mark's card**. Click a mark on the time graph: its card names the code and the other judges'
     marks within three seconds of it, and **Add deduction** deducts the code on your authority, exactly as if you had
     typed it. The mark is then a ring with a dot in it, and clicking it again offers **Remove
     deduction**. A mark the judges agreed on reads *Matched* and has nothing to add. The card warns you,
     and lets you go on, when a judge has not given *Done* or you have already added the same code: if
     another judge marks the same error after you have added it, it is **deducted twice**, once by the
     panel and once by you. The graph then shows the ring and the range in orange, and the publish confirmation lists it;
     remove yours. **×**, Escape or a click elsewhere closes the card.
   - **Add deduction**, under the A panel's title and above its list of matched deductions: type a deduction code (`70A` or `70a`: codes
     are taken in either case), read its name beside the box, and press **Add** or Enter.
     In IWUF events an A-panel code added this way counts as a deduction of the **A score**, as if
     the panel had agreed on it: the A component drops, the explanation lists it under A as the head
     judge's, and the A panel's graph names it under *Head judge's deductions* as a badge, and it is
     not listed among the adjustments. Hover over the badge for its code, value and description; the
     **×** on the badge deletes that deduction. A choreography code (80 to 86) is yours alone and
     comes off the **final score**, not the A score: it is listed under **Adjustments**, as a time
     deduction is.
     In a taiji event each of the codes 01, 02, 04, 05 and 06 takes at most 0.3 off the A score in
     one routine. The graph still shows every deduction the judges agreed on and every one you
     added, and the explanation says how much of them was not taken; the display lists only the
     ones that counted.
   - **Add time deduction**, under the timer, opens the time deduction: enter the amount,
     choose **Over** or **Under**, and give the seconds. Over or under and the seconds are filled
     in from the timer when it shows the routine outside the limits (the timer's panel names the
     limits beside its title and says *Over by …* or *Under by …* above the button), and you can change them; the amount is always
     yours to enter, and nothing is deducted until you press **Add**. It is taken off the result,
     with a reason such as *Time: over by 3.2 s*. **Cancel** or Esc closes it with nothing added.
     Once added, the deduction stands in the button's place as a badge, such as *0.2 · over 3.2 s*,
     and is not listed among the adjustments. The **×** on the badge removes the deduction, and
     **Add time deduction** is back.
   - **Add adjustment**, under **Adjustments**, opens the form for anything else: an amount, in the
     ruleset's increment, and a reason. Typing a deduction code as the reason fills in the code's
     value and records the adjustment under that code, as **Add deduction** does; change the amount
     and it is added as typed instead. An amount and a reason are taken off the result.

   The result is the same whether a deduction counts on the A score or on the result. Something
   typed into **Add deduction** or the adjustment's form and not added is pointed out beside it.
7. **Publish** (11.5, 11.6). The confirmation shows the result and the components, and names every
   problem: a position without a score, a difficulty judge with elements not yet marked, an A judge with marks not yet coded, a deduction taken twice, a declaration issue. The list keeps up
   while the confirmation is open, so a judge who finishes coding or marking leaves it as you
   watch; if a judge is still at it, wait for them to leave it. A difficulty judge who has marked
   everything is not listed, and can still change a mark until pressing **Submit**. Read it; it is the one
   confirmation in the system built to be re-read rather than tapped through (20.8). Confirming
   publishes: the display shows the result for the configured time (14.3), the result goes into the
   standings, and the ring moves to the next entry by itself after the auto-advance delay — 8 seconds
   unless the organizer changed it — while the display still shows the result (5.8, D24). Pressing
   **Next**, **Previous** or a row in that time is your move instead. If the organizer has turned
   auto-advance off, the ring stays on the published routine until you press **Next**.

The result is calculated by the ruleset as data (3): what you see is what the display and the results
show, to the same rounding (D8).

## Per-seat and per-panel reopen (7.5)

A judge cannot change a submitted score. If a judge needs to: **Reopen** on the position's row (or
reopen the whole panel) and the judge enters it again — or you do, on the position's behalf; the
earlier value is kept in the trail as superseded. Your own score is changed the same way. A panel is
re-judged the same way, by reopening it. A deduction judge's marks are locked the same way once the
judge has given *Done* (8.3): reopening that judge withdraws *Done*, keeps the marks and their codes,
and lets the judge add, change and remove marks again and then submit again (8.8).

**A judge can ask you for it (7.11).** A judge whose score or checklist is submitted, or who has given
*Done*, has **Ask to reopen** where the submit control stood. When one asks, that position's
**Reopen** pulses on your screen (it is highlighted steadily on a device set to reduce motion), and
the judge's score panel, row of the checklist matrix or line of the time graph is framed in the same
amber as the button's border. No notice is shown. Nothing else changes:
the input stands and counts until you reopen it, and whether to reopen is yours to decide. Pressing
the pulsing **Reopen** is the ordinary reopen. An ask ends
when you reopen the position or its panel, publish the routine or move the ring on. Asks are not kept
in the audit trail, and a restart of the server forgets those that stood; the judge can ask again.

**A score can be taken back for a moment (7.10).** After **Submit** a judge's tablet holds the score
for a short time (two seconds unless the organizer changed it) with an **Undo** button beside
**Submit**; until that time has run out you have not received the score, and the position reads as
waiting. If you move the ring on or publish while a judge's score is still held, it is not sent, and
the judge's tablet says so.

## Pairs (23)

For events whose ruleset allows pairing (USWU; not IWUF) and where the organizer has not turned it
off: point at a competitor in the event order and press **Pair** on that row to put them on the floor
with the current competitor. The button is on every row that can be the partner — any other
unpublished entry of the ring, in this event or another, whose event allows pairing under the same
ruleset — and on no other; on a touch screen it is always shown. Forming the pair does not move
the cursor. Each competitor has a floor position, *Front* and *Back* by default, swappable; every
judge device shows both and takes an input for each. Both start timing together and stop separately.
Publish each on its own, or **Publish both** with one confirmation showing both results; the display
shows each result in turn for the full time (23.11). **Unpair** keeps every input given. A routine of a
pair that must be redone is unpaired and redone alone; the partner is unaffected (23.8). After a pair,
**Next** continues from the entry you had navigated to, skipping the partner (23.9).

## Correcting a published result (12)

Make the entry current (navigate to it), **Reopen** with a reason, change what must change — an
adjustment, a score re-entered after a reopen, a corrected declaration — and publish again. The
result is marked *under review* in between, and both versions stay in the trail with the reason (12.3,
18.1). Standings and the public results follow the new result.

## Declarations (9)

A checklist judge sees the declared content as the ruleset lays it out and confirms each element;
each one shows in your matrix and counts as it is marked (9.2). The judge presses **Submit** when there
is nothing more to change, which takes every element marked (9.3, D6). When a
judge fails a technique, the connections directly before and after it are failed with it, on the
judge's screen and in your matrix, as the rules have it (9.2, D3); a failed connection fails nothing
else. An invalid
declaration is reported to you and the judge at once; proceed with a difficulty of zero (9.4). The
declared difficulty is shown above the difficulty panel's matrix, after *Nandu:*, but is not changed
from this application: ask the
organizer to correct it on the **Events** page ([operator-guide.md](operator-guide.md)).

## When something goes wrong

- **A judge's device fails.** Tell the organizer to swap it for a standby device, or enter a score on
  the position's behalf. For a marks or checklist position, the two remaining judges' agreement
  carries the panel; nothing stops (D2, D5).
- **Offline.** The badge changes at once and a notice says inputs are queued. Keep working: your
  commands, including a confirmed publish, are sent when the connection returns (16.4). Nothing is
  lost on a reload either (16.7).
- **The server restarts.** The ring returns to exactly where it was and your device resumes its seat
  (17.2, 17.3).
- **Ready?** The organizer can ask the ring's devices to confirm they are ready; every seat, yours
  included, answers with one tap and the organizer's readiness check shows who has (19.13).
- **Handing over the head judge seat** to another device: leave the seat with **Leave** and take it on
  the other device; or the organizer moves it; or the other device takes it once yours has been
  disconnected past the abandonment threshold (4.9, 6.6). The new device shows everything the seat had.
