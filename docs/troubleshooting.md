# When something goes wrong

What to do about what an organizer sees go wrong on the day. The likeliest cause comes first. What a judge can
put right alone is in the judges' own guides: [judge-guide.md](judge-guide.md#when-something-goes-wrong),
[head-judge-guide.md](head-judge-guide.md#when-something-goes-wrong) and
[timekeeper-guide.md](timekeeper-guide.md#when-something-goes-wrong).

## Starting the server

### "tpz.exe is not recognized"

PowerShell wants `.\tpz.exe serve`, with the dot and the backslash. Be in the installation's folder, the one
that holds `tpz.exe`.

### "Running scripts is disabled on this system"

Windows blocks `sample.ps1`. Run it like this, which changes no setting:

```powershell
powershell -ExecutionPolicy Bypass -File .\sample.ps1
```

### "A server is already running over the competition"

Use the server that runs, at the address in the message, or look for its terminal window and close it first. If
it has no window, end `tpz.exe` in the Task Manager. A server that crashed never causes this.

`tpz import`, `tpz seats` and `tpz setting` say this too: make the change in the organizer application, or stop
the server first. If no server runs, another of these commands was still at work: try again.

### "Only one usage of each socket address"

Another program has the port. If it is a Ten Point Zero server of another competition, such as the sample, close
that one. Otherwise choose a different port:

- `-listen :8090` for the server, after which every device must be seated again.
- `-feed-listen :8091` if the message begins with *feed listener*, after which only the relays need the new
  address.

### The first-start page appears instead of the competition

The server looks for the folder `competition` in the folder it is started from, and did not find yours. Do not
make an account. Stop it, and start it in the installation's folder or name the competition's folder with
`-location`.

### The server has stopped

Closing its terminal window stops it. Start it again the same way, with the same options: every ring is where it
was and the devices reconnect. If the machine is lost, follow
[the machine swap](backup-and-swap.md#the-machine-swap).

## Tablets and displays

### A tablet cannot open the address

1. The tablet is on the venue's Wi-Fi, not on a guest or mobile network.
2. The address is complete: `https://` if the server runs with `-tls`, and the port if one is shown.
3. The address is the venue network's and not a **VPN**'s: look under **Competition → Addresses**.
4. The **firewall** lets the program in: in Windows, *Allow an app through firewall*, tick `tpz.exe` for the kind
   of network the laptop is on.
5. The Wi-Fi lets devices reach one another. If no tablet reaches the laptop and the rest is right, use your own
   access point.

### The browser warns about the certificate

This is expected with `-tls`, once on each device: go on to the page. The certificate is the server's own.

### Every device went offline at once

The laptop is asleep or off the network, its terminal window was closed, or its address changed; else the access
point is down. Judges can finish the routine on the floor, and what they enter is sent on return. The next
competitor waits until the devices are back.

If the address changed, give the laptop the old one back before anything else: a device opened at a new address is
a new device, and what it had not sent stays behind at the old one. How to keep the address fixed is under
[the network](competition-setup.md#the-network).

### One tablet is offline

Do not reload it: the page cannot be opened until the connection is back, and until then it still takes what the
judge enters. Check its Wi-Fi. If it does not come back, [put a spare in the
seat](operator-guide.md#swapping-a-device).

### One tablet is frozen but connected

Reload the page, on the tablet or from **Operations → Devices → Actions → Reload**. It keeps its seat and what was
submitted; a score still in its undo time is lost and is entered again.

### "Page in the background while seated"

The judge opened another tab or application, or the screen went dark. Have them return to the page.

### "Clock not synchronised"

It passes within seconds of waking. If it does not, reload the page.

### A tablet is in the wrong seat

Move it from **Seats & layouts**. Or press **Leave** on it and open the right seat's code; while it is seated,
another seat's code does nothing. A tablet that was replaced or whose seat was released takes no code either until
**Take a seat** is pressed on it.

### "Held by another device"

Another device has the seat. Make sure nobody is judging from it, then confirm **Take over**.

### The head judge's laptop has failed

[Put a spare in the seat](operator-guide.md#swapping-a-device): at once if you move it, after two minutes if the
spare takes the seat itself.

### A display is dark or shows the wrong thing

If it is dark, look at the machine's sleep setting. If it shows the wrong thing, look at its mode: see
[The displays](operator-guide.md#the-displays).

## Judging

### "The competition is paused" on the judges' screens

Somebody pressed **Pause**, which stops the judges and timekeepers of every ring. Press **Resume**. What was
submitted is kept; a score still in its undo time was not sent, and the judge enters it again.

### A competitor is absent

The head judge presses **Next**. The entry is marked *passed, not published*.

### A passed competitor turns up

The head judge chooses them in the event order, or you move the entry behind the ring's place; once the ring is in
another event, move the whole event. If they never come, withdraw the entry.

### The ring moved on too early

The head judge presses **Previous**, or the row in the event order. What was submitted is kept; a score still in
its undo time is not. *Auto-advance after publishing* can be turned off on **Settings**.

### A published result is wrong

The head judge reopens it, corrects it and publishes again: see
[Correcting a published result](head-judge-guide.md#correcting-a-published-result). For a wrong nandu the order is:

1. The head judge reopens the result.
2. You correct the nandu on **Events & rings**, and confirm that the checklists given against the old one are
   discarded.
3. The difficulty judges mark the corrected one and submit.
4. The head judge publishes.

### The routine was judged under the wrong competitor

1. If the wrong entry was published, the head judge goes back to it and presses **Reopen**, with a reason, so that
   its result shows as under review until it is published again.
2. The head judge writes down the wrong entry's matched deductions and time deduction, then chooses the right
   competitor in the event order.
3. The judges give their scores and difficulty marks again there.
4. Deductions count only when two judges mark within three seconds, so they cannot be marked again from memory. The
   head judge enters each one written down with **Add deduction**, and the time deduction by hand; the deduction
   judges submit without marks.

The wrong entry keeps what it was given, and has to be emptied when its turn comes. The head judge chooses it in the
event order, and

1. presses **Reset** on the timer;
2. takes off every deduction, time deduction and adjustment they added;
3. reopens every panel, which reopens their own score with it.

Then the judges enter new scores, the head judge too if they had given one, the deduction judges remove the marks
that are there, and the difficulty judges set every element again: an element nobody changes keeps the mark of the
wrong performance.

What was given before counts until it is given again, and the publish confirmation does not name it. So the head judge
publishes only when every judge's row has its **Reopen** button again.

### I changed the wrong thing

On **Roster** and **Events & rings**, **Undo** in the header takes back the last 20 changes, until the browser's
page is reloaded. An import, a setting, a seat, a layout or a display is changed back by hand.

## The account, backups and the relay

### The password is forgotten

Set a new one on the server machine: see
[The organizer's password](competition-setup.md#the-organizers-password).

### The backup alert stays

The drive is full, gone or not answering. Choose another folder on **Settings**, under *Backups*, press **Save**, then
**Back up now**.

### The relay is silent

Judging does not depend on it, and it goes on serving its last copy. Check that `tpz relay` still runs on its
machine and that the machine is on the judging network; it catches up by itself. Its setup is in
[relay-host.md](relay-host.md).
