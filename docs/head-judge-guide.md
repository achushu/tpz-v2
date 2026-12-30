# Head judge's guide

Running a ring from the head judge application. The organizer's guide is [operator-guide.md](operator-guide.md).

## Taking your seat

The application runs on the ring's laptop at the address on the head judge seat's code; scanning the code
or opening its link takes the seat.

**Leave**, at the right of the header, frees the seat after one confirmation and returns to the join screen,
where another seat — and the language — can be chosen; everything the seat entered stays with the seat.

## A routine in short

1. The competitor is called for you: the first when you take the seat, the next a few seconds after each publish.
   Press **Next** only to go sooner, to pass somebody who is absent, or if the organizer has turned this off.
2. The timekeeper times the routine. You can press **Start** and **Stop** too.
3. Watch the inputs arrive. A position that has not finished is named.
4. Add what is yours: a deduction, a time deduction and, if you give one, your own score.
5. Press **Publish** and read the confirmation: it shows the result and lists the problems. An A judge who has not
   given *Done* is among them only while a mark has no code. Confirm, and the result is on the display.

- **A judge made a mistake:** **Reopen** at that judge's row.
- **A score judge's device failed:** **Enter on behalf**. Any other judge's: a standby device from the organizer; the
  other judges carry the panel meanwhile.
- **A published result is wrong:** go back to it, press **Reopen**, correct it and publish again.

## The screen

- **Header**: the ring, the seat, the current event and competitor, and at the right the connection badge and
  **Leave**. Hovering the badge shows this device's id and the last ping to the server.
- **Panels**: the current routine — both routines for a pair, each under its competitor's name — as three
  panels in a row. **Timer**; **Result**, the calculated result with its components; and a panel with **Publish**
  above **Explain score**, which opens how the result is made up in a dialog over the page (**Close**, Esc or a
  tap outside it closes it). Until every panel has a score the result reads `--`, and a panel without one reads 0
  among the components (`A: 5 B: 0 C: 0`).
- **Inputs**, below the panels: every input as it arrives, position by position, and the publish control again. A position
  that has not finished is named.
  A score panel's heading shows the spread between its highest and lowest score. Either **Publish** opens the
  same confirmation, and once the routine is published **Reopen** stands in its place.
- **Event order**, at the side: the running order, with each routine's state. How the ring moves on is under
  [Calling the next competitor](#calling-the-next-competitor).
- **Notices**: one that only tells of a change, such as the judges whose panel positions changed at an event
  boundary, goes by itself after ten seconds; a message from the organizer, a warning and an error stay until
  dismissed.

When the competitor on the floor changes the page returns to its top. Every dialog — a confirmation, the
explanation, a score entered on a position's behalf, the publish confirmation — closes without doing anything at
a click outside it or Esc; the time deduction's closes only with its **Cancel** or Esc.

## Calling the next competitor

When you take the head judge seat of a ring that has not started, its first entry is called for you: you sit
down to the first competitor. Once the routine is published the ring moves to the next entry by itself after the
auto-advance delay — 8 seconds unless the organizer changed it — while the display still shows the result. The
line under **Previous** and **Next** counts down: *Next competitor in 8 seconds.*, or *Next event in 8 seconds.*
after the last routine of an event. Press **Next**, **Previous** or a row in that time and the move is yours
instead. If the organizer has turned auto-advance off, the ring stays on the published routine until you press
**Next**.

- **Next** calls the next unpublished entry in running order, crossing into the next event when this one is
  done. Every device follows.
- **Previous** and the rows of the **Event order** let you go to any entry, including one already published.
- Leaving a routine that is not published asks once if anything was given for it or its timer was started, and
  keeps all of it; a competitor who did not appear is passed without a question.

The **Event order** is numbered down the list and follows the current competitor when the ring moves on. A
withdrawn competitor stays in it, greyed out with its name struck through, so that the numbers still agree with
an order printed earlier; the row cannot be chosen and the ring passes over it.

Tick **Hide completed events**, under **Previous** and **Next**, to leave out the events whose every routine is
published, with their competitors. The list says how many it leaves out, the rows that stay keep their numbers,
and the choice is kept on this device.

## The timer

The timekeeper starts and stops the timer; you can too, and so can both at once. In the **Timer** panel the
button at the right is **Start**, and **Stop** from the start on. It stays **Stop** once the timer is stopped:
press it again and the time is taken again, from the same start to that press, which is how a stop pressed too
early is put right. **Reset**, at the left, discards the timing after one confirmation and brings **Start** back.
Timed marks do not depend on the timer.

Where the ruleset has time limits for the event, the panel names them beside its title and, once the timer is
stopped, says *Over by …*, *Under by …* or *Within the limits* under the time, in seconds: at 1:35.8 against a
limit of 1:35 it says *Over by 0.8s*. The timekeeper's screen says neither.

**Add time deduction**, under the timer, opens a dialog for a deduction off the result:

1. Enter the amount, which is always yours to enter.
2. Choose **Over** or **Under**, and give the seconds. Both are filled in from the timer when it shows the
   routine outside the limits, and you can change them.
3. Press **Add**. Nothing is deducted until you do; **Cancel** or Esc closes the dialog with nothing added.

The deduction is taken off with a reason such as *Time: over by 3.2 s*. It then stands in the button's place as a
badge, such as *0.2 · over 3.2 s*, and is not listed among the adjustments. The **×** on the badge removes the
deduction, and **Add time deduction** is back.

## Scores

A score position shows its value. **Your own score** is optional and
counts on the ruleset's head judge panel.

**Entering a score on a position's behalf**: for a score position whose device has failed, **Enter on behalf**
takes the number the judge shows you on paper. The digits are all you type — the decimal point is placed for
you — and the **×** at the top right of the dialog, a click outside it or Esc closes it without entering
anything. The score is marked as entered on behalf, everywhere, with your seat and the position; on your screen
it reads *From head judge*.

Once the position has a score its button is **Reopen**: reopen it, and **Enter on behalf** is back for the
corrected number. What reopening does is under [Reopening a judge or a panel](#reopening-a-judge-or-a-panel).

**A score can be taken back for a moment.** After **Submit** a judge's tablet holds the score for a short time
(two seconds unless the organizer changed it) with an **Undo** button beside **Submit**; until that time has run
out you have not received the score, and the position reads as waiting. If you move the ring on or publish while
a judge's score is still held, it is not sent, and the judge's tablet says so.

## Deductions

There are three inputs: a deduction by code, a time deduction (**Add time deduction**, under [the timer](#the-timer)) and
[anything else](#other-adjustments). The first two each become a badge where they were added, whose **×** takes
them off again; anything else is listed under **Adjustments**, where **Remove** does. All of it can be taken off
until you publish.

**The time graph.** A marks panel is a time graph with one line for each judge, headed by the position, its
seat, whether its device is connected and *Done* when the judge has finished. Time runs from the timer's start,
or from the first mark when the routine is not being timed. On the line:

- an empty circle is a mark without a code yet;
- a filled circle carries its code above it, stepped upwards where marks crowd together;
- a ring with a dot in it is a mark you deducted yourself, from its card;
- a pair of thin, faint vertical bars stands at the first and last matched marks of each deduction the panel
  agreed on.

Above the graph, under the panel's title, the codes of the matched deductions are listed in order.

A judge cannot give *Done* while the routine's timer is running: the judge's **Submit** reads *Submit after the
routine* until the timer is stopped or reset. A judge who has given *Done* has **Reopen** on the line, and
**Reopen panel A** beside the title does the same for every judge of the panel: see
[Reopening a judge or a panel](#reopening-a-judge-or-a-panel).

**A mark's card.** Click a mark on the time graph: its card names the code and the other judges' marks within
three seconds of it, and **Add deduction** deducts the code on your authority, exactly as if you had typed it.
Clicking the mark again offers **Remove deduction**. A mark the judges agreed on reads *Matched* and has nothing
to add. **×**, Escape or a click elsewhere closes the card.

The card warns you, and lets you go on, when a judge has not given *Done* or you have already added the same
code: if another judge marks the same error after you have added it, it is **deducted twice**, once by the panel
and once by you. The graph then shows the ring and the range in orange, and the publish confirmation lists it;
remove yours.

**Add deduction**, under the A panel's title and above its list of matched deductions: type a deduction code
(`70A` or `70a`: codes are taken in either case), read its name beside the box, and press **Add** or Enter.

- In IWUF events an A-panel code added this way counts as a deduction of the **A score**, as if the panel had
  agreed on it: the A component drops, the explanation lists it under A as the head judge's, and the A panel's
  graph names it under *Head judge's deductions* as a badge, and it is not listed among the adjustments. Hover
  over the badge for its code, value and description; the **×** on the badge deletes that deduction.
- A choreography code (80 to 86) is yours alone and comes off the **final score**, as a time deduction does, not the
  A score: it is listed under **Adjustments**.

The result is the same whether a deduction counts on the A score or on the result. Something typed into **Add
deduction** or the adjustment's form and not added is pointed out beside it.

In a taiji event each of the codes 01, 02, 04, 05 and 06 takes at most 0.3 off the A score in one routine. The
graph still shows every deduction the judges agreed on and every one you added, and the explanation says how much
of them was not taken; the display lists only the ones that counted.

## Difficulty

A difficulty panel is a **matrix**: a column for each declared movement and connection, in the order of the sheet,
and a row for each judge, with ✓ where the judge confirmed the element and ✗ where the judge failed it. The judge,
a *checklist* judge, sees the declared content as the ruleset lays it out. Each element comes in as the judge marks it and counts at
once: the difficulty score starts at 0 and rises as elements are confirmed by two judges. An element not marked
yet is empty, and the row reads *Waiting* until there is none.

The judge presses **Submit** when there is nothing more to change, which takes every element marked. It changes
nothing in the matrix or the score: it locks the marks, and **Reopen** appears at the right of the judge's name,
as on the time graph: see [Reopening a judge or a panel](#reopening-a-judge-or-a-panel).

When a judge fails a technique, the connections directly before and after it are failed with it, on the judge's
screen and in your matrix, as the rules have it; a failed connection fails nothing else.

Above the matrix the declared difficulty reads as it was declared, sections separated by a bar:
`Nandu: 312A+324B 323B+1 | 323A+3 | 143B`. It is not changed from this application: ask the organizer to correct
it on the **Events & rings** page ([operator-guide.md](operator-guide.md)). An invalid declaration is reported to
you and the judge at once; proceed with a difficulty of zero.

## Other adjustments

**Add adjustment**, under **Adjustments**, opens the form for anything else: an amount, in the ruleset's
increment, and a reason. Typing a deduction code as the reason fills in the code's value and records the
adjustment under that code, as **Add deduction** does; change the amount and it is added as typed instead. An
amount and a reason are taken off the result.

## The reference sidebar

**Reference**, the sidebar at the right of the screen, explains whatever you last clicked:

- a mark on the time graph: its code's name and the other judges' marks within three seconds of it, each with the
  code its judge used, which is the comparison to make before you correct a code;
- a code in the list of matched deductions: the marks that matched for it;
- one of your own deductions: its code;
- a column heading of the difficulty matrix or a combination after *Nandu:*: the movement's name and grade.

It changes only when you click, never because a judge marks, and **Back** or Escape empties it. With **Add
deduction** or an adjustment's reason in use it lists your own codes, under *Choreography*, and the event's A
codes, follows what you type and shows a complete code on a card; you still type the code, a click on a row fills
nothing. **Hide reference** puts it away, and on a narrow screen it is hidden until you open it and then takes the
whole screen. The A judges have the same sidebar, **Codes**, with the codes for the event.

## Publishing

**Publish** opens the confirmation, which shows the result and the components, and lists these problems:

- a position without a score;
- a difficulty judge with elements not yet marked;
- an A judge with marks not yet coded;
- a deduction taken twice;
- a deduction or an adjustment typed but not added.

The list keeps up while the confirmation is open, so a judge who finishes coding or marking leaves it as you
watch; if a judge is still at it, wait for them to leave it. A difficulty judge who has marked everything is not
listed, and can still change a mark until pressing **Submit**. Read it; it is the one confirmation in the system
built to be re-read rather than tapped through.

Confirming publishes: the display shows the result for the configured time, the result goes into the standings,
and the ring [moves on by itself](#calling-the-next-competitor).

The result is calculated by the ruleset as data: what you see is what the display and the results show, to the
same rounding.

## Reopening a judge or a panel

A judge cannot change what is submitted; **Reopen** on the position's row lets them, and reopening the whole panel
does the same for each of its judges.

- **A score**: the judge enters it again — or you do, on the position's behalf; the earlier value is kept in the
  trail as superseded. Your own score is changed the same way.
- **Deduction marks**, locked once the judge has given *Done*: *Done* is withdrawn, the marks and their codes stay,
  and the judge is told to check them, can add, change and remove marks again, and then submits again.
- **A difficulty checklist**, locked once the judge has pressed **Submit**: the judge goes on from what was submitted,
  and then submits again.

**A judge can ask you for it.** A judge whose score or checklist is submitted, or who has given *Done*, has **Ask
to reopen** where the submit control stood. When one asks, that position's **Reopen** pulses on your screen (it is
highlighted steadily on a device set to reduce motion), and the judge's score panel, row of the checklist matrix
or line of the time graph is framed in the same amber as the button's border. No notice is shown. Nothing else
changes: the input stands and counts until you reopen it, and whether to reopen is yours to decide. Pressing the
pulsing **Reopen** is the ordinary reopen. An ask ends when you reopen the position or its panel, publish the
routine or move the ring on. Asks are not kept in the audit trail, and a restart of the server forgets those that
stood; the judge can ask again.

## Correcting a published result

Make the entry current (navigate to it), **Reopen** with a reason, change what must change — an
adjustment, a score re-entered after a reopen, a corrected declaration — and publish again. The
result is marked *under review* in between, and both versions stay in the trail with the reason.
Standings and the public results follow the new result.

## Pairs

For events whose ruleset allows pairing (USWU; not IWUF) and where the organizer has not turned it
off: point at a competitor in the event order and press **Pair** on that row to put them on the floor
with the current competitor. The button is on every row that can be the partner — any other
unpublished entry of the ring, in this event or another, whose event allows pairing under the same
ruleset — and on no other; on a touch screen it is always shown. Forming the pair does not move
the cursor. Each competitor has a floor position, *Front* and *Back* by default, swappable; every
judge device shows both and takes an input for each. Both start timing together and stop separately.
Publish each on its own, or **Publish both** with one confirmation showing both results; the display
shows each result in turn for the full time. **Unpair** keeps every input given. A routine of a
pair that must be redone is unpaired and redone alone; the partner is unaffected. After a pair,
**Next** continues from the entry you had navigated to, skipping the partner.

## When something goes wrong

- **A judge's device fails.** Tell the organizer to swap it for a standby device, or enter a score on
  the position's behalf. For a marks or checklist position, the two remaining judges' agreement
  carries the panel; nothing stops.
- **Offline.** The badge changes at once and a notice says inputs are queued. Keep working: your
  commands, including a confirmed publish, are sent when the connection returns. Do not reload the
  page while you are offline: it cannot be opened again until the connection is back.
- **The server restarts.** The ring returns to exactly where it was and your device resumes its seat.
- **Ready?** The organizer can ask the ring's devices to confirm they are ready; every seat, yours
  included, answers with one tap and the organizer's readiness check shows who has.
- **Handing over the head judge seat** to another device: leave the seat with **Leave** and take it on
  the other device; or the organizer moves it; or the other device takes it once yours has been
  disconnected past the abandonment threshold. The new device shows everything the seat had.
