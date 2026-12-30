# Backups, restore and the machine swap

How the competition's data is kept safe during the day and how a replacement machine takes over.
Everything here is a **competition log file**: a zip
archive holding the store's log entry for entry, the derived state as a snapshot, and the device
health history. It is not a competition file; it never passes through import.

The organizer runs the competition from the admin panel.

## What a backup is

- Written from a consistent online copy of the store (`VACUUM INTO`), so the competition never
  pauses and nothing acknowledged before the backup started is missing from it.
- Complete: every log entry with its sequence, time, actor and device, plus the state snapshot a
  restore is checked against, plus the `devices/` health history. A scheduled backup carries the history
  at one sample a minute for each device, as the server itself keeps anything older than an hour; a backup
  taken with **Back up now**, a download and `tpz export` carry every sample. If the history cannot be
  copied the backup is still written, `manifest.json` names what is missing (`devices_left_out`) and the
  readiness check's *backup* item warns.
- Self-describing: `manifest.json` carries the store format version, the competition's name, the
  server address it was served on, the last sequence number and the database's checksum.

## Scheduled and on-demand backups

Backups are on from the start. On the organizer's **Settings** page, under *Backups → Settings*, saved
together with one **Save**:

| Setting | Meaning | Default |
|---|---|---|
| Backup location | A folder the server can write to, typed or chosen with **Browse…**, which shows the folders of the server machine, not of the one the page is open on. Use another disk, a USB drive, or a network share — not the competition location itself. Emptied, it turns the scheduled backups off. | the folder `backups` beside the competition's |
| Backup interval | Minutes between scheduled backups; 0 turns the schedule off. | 15 |
| Scheduled backups to keep | The newest scheduled files kept; older ones are deleted. Manual backups are never deleted. | 48 (twelve hours at 15 minutes) |

The default location is on the competition's own disk: it covers a damaged store or a mistake, not a lost
disk or laptop. Choose a folder on another disk before the day.

Files are named for the competition, `Lakeside_Open-competition-log-YYYYMMDD-HHMMSS.zip`, with `-manual` for
backups taken with **Back up now**. Only files with the competition's own name are counted and deleted, so
competitions may share a location; after a competition is renamed, the files under its old name stay until
you delete them. The readiness check's *backup* item passes when the location is writable and the
last backup succeeded, warns when the location was emptied or the last backup failed, and fails when the
location cannot be written. It also warns when a backup has been written for more than a minute
without ending, which is what a drive that has stopped answering looks like.

A scheduled backup that fails raises an alert, one however long it goes on failing, and the first
backup written clears it. The server tries again by itself: after half a minute, then after twice as
long each time, and at least once an interval. The Settings page shows when the next try is. Judging is
not held up while a backup is written or while its drive does not answer.

From the command line, with or without the server running:

```bash
tpz export competition backup.zip
```

The *Complete backup* button under *Backups → Export* on the Settings page writes the same file to the
browser's downloads folder.

## Restoring

A restore goes into an **empty** location only. It recreates the log exactly as exported, rebuilds the
state from it and compares the result with the snapshot in the file; a mismatch, a damaged database
or a file of another store format is refused and nothing is left behind: a backup is restored with the
version that made it, or one of the same store format. No command is issued
and nothing is re-dated: the audit trail is the same before and after.

Two ways:

1. **At first start, in the browser.** Start `tpz serve` on the new machine with a new (empty)
   location, open the admin panel, and under *Or restore a backup* choose the file. The
   page reloads to the competition's own sign-in; the account and password are the ones from the
   original machine. This route is only offered while the location has no organizer account and no
   log entries.
2. **From the command line**, before starting the server:

   ```bash
   tpz restore backup.zip new-competition
   ```

   then `tpz serve -location new-competition`.

Both refuse a location that already holds data, with the reason.

## The machine swap

Moving a running competition to a replacement machine, losing nothing acknowledged before the
backup. Rehearse this once before the first event.

1. **Take a backup now** on the old machine if it still runs: *Back up now* on the Settings page, or
   `tpz export <location> swap.zip`. If it does not run, take the newest file from the backup
   location. If the disk is readable, copying the whole competition folder to the new machine is
   also a complete move — start the server over the copy and skip to step 4.
2. **Stop the old server**, or make sure it cannot come back on the network with the same address
   (two servers at one address would split the devices).
3. **Give the new machine the old server's address.** Devices hold their identity per server
   address: with the same address and port, every tablet reconnects into its seat without
   being seated again. Set the static address on the new machine, or move the router's reservation
   to its hardware address. A new machine that has several addresses takes up the old one by itself when it
   is among them. If the address must change, the start-up warning says so and every
   device must scan its seat code again.
4. **Restore** by either route above and start serving. The start-up line names the competition
   and the address; the readiness check shows whether the address matches the one recorded in
   the file (*address* item) and whether the backup location is reachable from the new machine.
   With `-tls`, a restored server has a new certificate, and each device asks once more whether to trust it.
   Copying the whole competition folder (step 1) keeps the old one.
5. **Check the operations view**: rings return to the state they were in at the backup.
   Anything judged after the backup was taken is gone with the old machine; the head judges of the
   affected rings compare their screens with the paper record, if one was kept, and re-enter what is
   missing.
6. **Set the backup location again** if it was a folder on the old machine.

## Verifying a location

```bash
tpz verify competition
```

rebuilds the state from the log and compares it with the stored state. It is what a restore does
before accepting a file, available at any time.
