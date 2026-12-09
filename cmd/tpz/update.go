package main

import (
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"tpz/internal/store"
	"tpz/internal/update"
)

// Updating an installation (task 54; 1.8–1.10, design §14). There are two
// ways in, and both end in applyUpdate:
//
//   - "tpz update <installation>", run from an unpacked update package with
//     the server stopped (the package's update.bat and update.sh run it);
//   - the organizer application, which hands a verified package to a
//     running server: serve stops, and handOver applies the package, starts
//     the new version and stays until it ends.
//
// internal/update exchanges the files and keeps the previous version. What
// concerns the competition is here: a package whose program cannot open the
// competition is refused, a copy of the database is kept before a version
// that will convert it, and going back restores that copy only while
// nothing has been accepted since.

// updateCommand is "tpz update".
func updateCommand(args []string) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	location := fs.String("location", "", "the competition location the installation serves (default: the folder \"competition\" inside it)")
	rollback := fs.Bool("rollback", false, "put back the version kept from before the last update")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	own := filepath.Dir(exe)

	if *rollback {
		install := own
		if fs.NArg() == 1 {
			if install, err = filepath.Abs(fs.Arg(0)); err != nil {
				return fail(err)
			}
		} else if fs.NArg() > 1 {
			usage()
			return 2
		}
		j, restored, err := rollbackUpdate(install)
		if err != nil {
			return fail(err)
		}
		update.WriteStatus(install, update.Status{At: time.Now().UTC().Round(time.Second), From: j.From, To: j.To, Outcome: update.RolledBack, Detail: "put back with tpz update -rollback"})
		fmt.Printf("%s is back at version %s (version %s was put aside)\n", install, j.From, j.To)
		if restored {
			fmt.Printf("  the competition in %s is as it was before the update: nothing had been accepted since\n", j.Database.Location)
		}
		fmt.Println("  a server that is still running keeps running the version it started with: stop it and start it again")
		return 0
	}

	if fs.NArg() != 1 {
		usage()
		return 2
	}
	install, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	if sameFolder(install, own) {
		return fail(fmt.Errorf("%s is the update package itself: name the installation to update", install))
	}
	p, err := update.Open(own)
	if err != nil {
		return fail(fmt.Errorf("%s is not an update package: %w", own, err))
	}
	defer p.Close()
	if _, err := update.Installed(install); err != nil {
		return fail(err)
	}
	if err := writable(filepath.Join(install, p.Program())); err != nil {
		return fail(fmt.Errorf("%s cannot be replaced (%v): if the server is running, stop it first, or apply the update from the organizer application's Setup page instead", filepath.Join(install, p.Program()), err))
	}
	loc := *location
	if loc == "" {
		loc = filepath.Join(install, "competition")
	}
	if loc, err = filepath.Abs(loc); err != nil {
		return fail(err)
	}
	j, err := applyUpdate(p, install, loc)
	if err != nil {
		return fail(err)
	}
	update.WriteStatus(install, update.Status{At: j.At, From: j.From, To: j.To, Outcome: update.Updated})
	fmt.Printf("%s is updated from version %s to %s: %d files replaced, %d added, %d removed\n", install, j.From, j.To, len(j.Replaced), len(j.Added), len(j.Removed))
	switch {
	case j.Database == nil:
		fmt.Printf("  no competition was found in %s; if the competition is kept elsewhere it is untouched\n", loc)
	case j.Database.Copied:
		fmt.Printf("  the competition in %s will be converted when version %s first opens it; a copy of its database from before is kept\n", loc, j.To)
	default:
		fmt.Printf("  the competition in %s is untouched\n", loc)
	}
	fmt.Printf("  start the server as before. To go back to version %s: %s update -rollback\n", j.From, filepath.Join(install, p.Program()))
	return 0
}

// applyUpdate applies a package to an installation that serves the
// competition in location. A program that reads an older store format than
// the competition is stored in is refused before anything changes (1.10).
// Where the new program will convert the store, or does not say which
// format it writes, the database is copied into the kept previous version
// first; the caller makes sure no server has it open.
func applyUpdate(p *update.Package, install, location string) (*update.Journal, error) {
	format, lastSeq, err := store.Peek(location)
	if err != nil {
		return nil, fmt.Errorf("reading the competition in %s: %w", location, err)
	}
	if format > 0 && p.StoreFormat != 0 && p.StoreFormat < format {
		return nil, fmt.Errorf("version %s cannot open the competition in %s: it reads store format %d and the competition is stored in format %d", p.Version, location, p.StoreFormat, format)
	}
	j, err := p.Apply(install, update.Options{Protect: []string{location}})
	if err != nil {
		return nil, err
	}
	if format == 0 {
		return j, nil
	}
	undo := func(err error) (*update.Journal, error) {
		if _, rerr := update.Rollback(install); rerr != nil {
			return nil, fmt.Errorf("%w; and the installation could not be put back: %v", err, rerr)
		}
		return nil, fmt.Errorf("%w; the installation is as it was", err)
	}
	j.Database = &update.Database{Location: location, Format: format, LastSeq: lastSeq}
	if p.StoreFormat == 0 || p.StoreFormat > format {
		if err := copyFiles(store.DatabaseFiles(location), update.DatabaseCopy(install)); err != nil {
			return undo(fmt.Errorf("copying the competition's database before the update: %w", err))
		}
		j.Database.Copied = true
	}
	if err := update.SaveJournal(install, j); err != nil {
		return undo(err)
	}
	return j, nil
}

// rollbackUpdate puts back the version kept from before the last update.
// If the newer version has converted the competition's store, the previous
// one cannot open it: the copy from before the update is restored when the
// log has not grown since, and otherwise the rollback is refused, because
// an accepted command is never given up to change versions (17.1).
func rollbackUpdate(install string) (j *update.Journal, restored bool, err error) {
	if j, err = update.Previous(install); err != nil {
		return nil, false, err
	}
	if j == nil {
		return nil, false, fmt.Errorf("%s: %w", install, update.ErrNoPrevious)
	}
	if db := j.Database; db != nil {
		format, lastSeq, err := store.Peek(db.Location)
		if err != nil {
			return nil, false, fmt.Errorf("reading the competition in %s: %w", db.Location, err)
		}
		if format > db.Format {
			if !db.Copied || lastSeq != db.LastSeq {
				return nil, false, fmt.Errorf("version %s converted the competition in %s to store format %d and %d commands have been accepted since; version %s reads format %d and cannot open it, so version %s stays installed",
					j.To, db.Location, format, lastSeq-db.LastSeq, j.From, db.Format, j.To)
			}
			if err := restoreDatabase(update.DatabaseCopy(install), db.Location); err != nil {
				return nil, false, fmt.Errorf("restoring the competition's database from before the update: %w", err)
			}
			restored = true
		}
	}
	if _, err := update.Rollback(install); err != nil {
		return nil, restored, err
	}
	return j, restored, nil
}

// restoreDatabase replaces a location's database files with the copies in
// from. The copies are written beside the database first, so that a failed
// copy leaves the database as it is.
func restoreDatabase(from, location string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	var staged []string
	for _, e := range entries {
		dst := filepath.Join(location, e.Name()+".restoring")
		if err := copyFile(filepath.Join(from, e.Name()), dst); err != nil {
			for _, s := range staged {
				os.Remove(s)
			}
			return err
		}
		staged = append(staged, dst)
	}
	if len(staged) == 0 {
		return errors.New("the copy is empty")
	}
	for _, f := range store.DatabaseFiles(location) {
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	for _, s := range staged {
		if err := os.Rename(s, s[:len(s)-len(".restoring")]); err != nil {
			return err
		}
	}
	return nil
}

func copyFiles(files []string, dir string) error {
	for _, f := range files {
		if err := copyFile(f, filepath.Join(dir, filepath.Base(f))); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// writable reports why a file cannot be opened for writing; a program that
// is running cannot be, on Windows and Linux. A missing file is no obstacle.
func writable(p string) error {
	// A program that has just ended can stay in use for a moment, while the
	// system lets go of it or a virus scanner reads it: ask for a few seconds
	// before believing it.
	var err error
	for wait := 0; wait < 30; wait++ {
		var f *os.File
		if f, err = os.OpenFile(p, os.O_RDWR, 0); err == nil {
			return f.Close()
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

func sameFolder(a, b string) bool {
	ai, err1 := os.Stat(a)
	bi, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ai, bi)
}

// ---- the hand-over ----

// handover is what serve leaves for handOver: the update the organizer
// confirmed and how this server was started.
type handover struct {
	install  string
	zip      string
	location string
	// args are the program's arguments, "serve" first.
	args []string
	// probe is the address on this machine that answers when a server is
	// serving again; "" when the address is not known in advance.
	probe string
}

// handOver applies an update after serve has stopped and closed the store,
// starts the new version with this server's arguments and stays, so that
// the terminal the operator started the server in keeps it: the new version
// writes to it, an interrupt reaches both, and this program ends when the
// new one does, with its exit code.
//
// If the package cannot be applied, the version that was running starts
// again. If the new version does not come to serve, the previous version is
// put back and started (1.10). Either way the outcome is kept for the
// organizer's page.
func handOver(h *handover) int {
	say := func(format string, a ...any) { fmt.Printf("update: "+format+"\n", a...) }
	program := filepath.Join(h.install, update.ProgramName(runtime.GOOS))
	args := h.args
	if !contains(args, "-no-open") {
		// The organizer's page is open already: it is where this began.
		args = append(append([]string{}, args...), "-no-open")
	}
	// The outcome names versions as the organizer was shown them: the
	// installed package's and the new package's, which are the programs' own
	// in every package the packager built.
	status := update.Status{From: Version}
	if m, err := update.Installed(h.install); err == nil {
		status.From = m.Version
	}
	record := func(outcome, detail string, pid int) {
		status.At, status.Outcome, status.Detail, status.PID = time.Now().UTC().Round(time.Second), outcome, detail, pid
		if err := update.WriteStatus(h.install, status); err != nil {
			say("the outcome could not be recorded: %v", err)
		}
	}
	// resume starts the program the installation holds now, which is the
	// version that was running, records why, and stays until it ends.
	resume := func(outcome, detail string) int {
		say("starting version %s again", Version)
		c, err := startProgram(program, args)
		if err != nil {
			say("%s could not be started: %v", program, err)
			record(update.Failed, fmt.Sprintf("%s; and version %s could not be started again: %v", detail, Version, err), 0)
			return 1
		}
		record(outcome, detail, c.cmd.Process.Pid)
		return c.wait()
	}

	var j *update.Journal
	p, err := update.Open(h.zip)
	if err == nil {
		status.To = p.Version
		say("applying version %s", p.Version)
		j, err = applyUpdate(p, h.install, h.location)
		p.Close()
	}
	os.Remove(h.zip)
	if err != nil {
		say("not applied: %v", err)
		return resume(update.Failed, err.Error())
	}

	say("version %s is installed; starting it", j.To)
	c, err := startProgram(program, args)
	if err == nil {
		if err = c.serving(h.probe); err == nil {
			record(update.Updated, "", c.cmd.Process.Pid)
			return c.wait()
		}
		c.kill()
	}
	say("version %s did not start: %v", j.To, err)
	if _, _, rerr := rollbackUpdate(h.install); rerr != nil {
		say("the previous version could not be put back: %v", rerr)
		record(update.Failed, fmt.Sprintf("version %s did not start (%v), and the previous version was not put back: %v", j.To, err, rerr), 0)
		return 1
	}
	say("version %s is back", Version)
	return resume(update.RolledBack, fmt.Sprintf("version %s did not start: %v", j.To, err))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// child is a started program.
type child struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

// startProgram starts a program on this program's terminal, in its working
// folder and with its environment.
func startProgram(program string, args []string) (*child, error) {
	cmd := exec.Command(program, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &child{cmd: cmd, done: make(chan struct{})}
	go func() {
		c.err = cmd.Wait()
		close(c.done)
	}()
	return c, nil
}

// wait stays until the program ends and returns its exit code. This
// program has nothing left to do but wait, perhaps for the rest of the day,
// so it first gives back the memory its time as a server left behind.
func (c *child) wait() int {
	debug.FreeOSMemory()
	<-c.done
	if code := c.cmd.ProcessState.ExitCode(); code >= 0 {
		return code
	}
	return 1
}

func (c *child) kill() {
	c.cmd.Process.Kill()
	<-c.done
}

// serving waits until the program answers on the probe address, and fails
// when it ends first or does not answer in time. The probe asks this
// machine's own server for its address and sends nothing, so a self-signed
// certificate (21.5) is accepted. Without a probe address, a program still
// running after a few seconds is taken to be serving.
func (c *child) serving(probe string) error {
	const patience = 90 * time.Second
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	start := time.Now()
	for {
		select {
		case <-c.done:
			if c.err != nil {
				return fmt.Errorf("it stopped at once (%v)", c.err)
			}
			return errors.New("it stopped at once")
		case <-time.After(250 * time.Millisecond):
		}
		if probe == "" {
			if time.Since(start) > 5*time.Second {
				return nil
			}
			continue
		}
		if resp, err := client.Get(probe); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		if time.Since(start) > patience {
			return fmt.Errorf("it did not answer on %s within %s", probe, patience)
		}
	}
}
