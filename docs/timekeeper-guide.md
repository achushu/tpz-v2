# Timekeeper's guide

The timekeeper application (task 52; Requirement 6) runs on a tablet in the ring's timekeeper seat:
scan the seat's code once, and the tablet is seated until it is released (4.7, 4.8).

## The screen

The header shows the ring, the seat, the current event and competitor, and the connection badge. The
main area is the timer, from the top: its state and who started or stopped it (*Running · by
Timekeeper*, *Stopped at 1:24.3 · by Head judge*), **Reset**, the elapsed time and one large
button, **Start** and then **Stop**. The time limits and whether the routine was under or
over them are the head judge's to read (6.7); here a stopped time only changes colour when it is
outside them.

## Timing a routine

1. When the head judge calls the competitor, the name appears. Nothing else is needed from you until the
   routine begins.
2. **Start** at the first movement, as the rules define. The head judge may press start too; if both
   of you do, the earlier tap counts (6.1).
3. **Stop** at the end. The duration is shown to the head judge, who adds a time deduction, if any,
   as an adjustment (6.7, 11.3); it is never offered or applied by the application. The button
   stays **Stop**: if you stopped too early, press it again and the time is taken again, from the
   same start to that press (6.4).
4. For a **pair**, both routines start together with one tap and stop separately: each competitor
   has a timer of their own, one under the other, named with the floor position, with its own
   **Stop** and **Reset** (23.6).
5. **Reset**, above the time, asks for confirmation; it clears the timer for a routine that must
   be timed again, and **Start** is back.

Taps are stamped in the server's time from the tablet's clock estimate, never from the tablet's clock
(6.4): a tablet with a wrong clock times correctly. Until the tablet has synchronised after waking or
reconnecting, the badge shows *not ready* and taps are refused (22.7); this takes a few seconds.

## When something goes wrong

- **Offline.** The badge changes at once. Your taps are still taken and sent when the connection
  returns, with the moment you tapped (16.4). Keep timing.
- **The tablet dies.** The head judge can start and stop the timer from the head judge application; the
  organizer can give the seat to a standby tablet, which shows the timer as it stands (4.10).
- **Asleep.** Wake the tablet; it reconnects and resynchronises by itself within a few seconds. Keep it
  on its charger with the screen timeout set per the setup guide (20.7).
- **Ready?** A prompt from the organizer; tap once to confirm (19.13).
