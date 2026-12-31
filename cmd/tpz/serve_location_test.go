package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
	"tpz/internal/update"
)

// Most of these run "tpz" as programs of their own, since what is tested is one
// program beside another, or after one that was killed.

// serveProgram starts "tpz serve" over a location with what it prints kept,
// which is to be read only once the program has ended.
func serveProgram(t *testing.T, program, location, listen, feed string) (*child, *bytes.Buffer) {
	t.Helper()
	out := &bytes.Buffer{}
	cmd := exec.Command(program, "serve", "-location", location, "-listen", listen, "-feed-listen", feed, "-no-qr", "-no-open")
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &child{cmd: cmd, done: make(chan struct{})}
	go func() {
		c.err = cmd.Wait()
		close(c.done)
	}()
	t.Cleanup(c.kill)
	return c, out
}

// refused waits for a program that is to end by itself, and returns what it
// printed.
func refused(t *testing.T, c *child, out *bytes.Buffer) string {
	t.Helper()
	select {
	case <-c.done:
	case <-time.After(20 * time.Second):
		c.kill()
		t.Fatalf("the server runs, want it refused:\n%s", out)
	}
	if code := c.cmd.ProcessState.ExitCode(); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	return out.String()
}

// runProgram runs a program to its end, and returns what it printed and its
// exit code.
func runProgram(t *testing.T, program string, args ...string) (said string, code int) {
	t.Helper()
	cmd := exec.Command(program, args...)
	out, err := cmd.CombinedOutput()
	var ended *exec.ExitError
	if err != nil && !errors.As(err, &ended) {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func programFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), update.ProgramName(runtime.GOOS))
	if err := os.WriteFile(p, buildProgram(t, "v-test"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func recordedAddress(t *testing.T, location string) string {
	t.Helper()
	s, err := store.Open(location, domain.New(nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	address, err := s.Meta(context.Background(), lastMeta)
	if err != nil {
		t.Fatal(err)
	}
	return address
}

// TestOneServerOverALocation: a second server over a location is refused with
// the reason and the first one's address, whatever its ports, and changes
// nothing. A server that was killed does not stop the next.
func TestOneServerOverALocation(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the program and starts it")
	}
	program, location := programFile(t), filepath.Join(t.TempDir(), "competition")
	addr := freeAddr(t)
	first, _ := serveProgram(t, program, location, addr, "off")
	if err := first.serving(probeURL("http", addr)); err != nil {
		t.Fatalf("the first server: %v", err)
	}

	for _, listen := range []string{freeAddr(t), addr} {
		second, said := serveProgram(t, program, location, listen, "off")
		if got := refused(t, second, said); !strings.Contains(got, "already") || !strings.Contains(got, "http://"+addr) {
			t.Errorf("a second server on %s, beside the first on %s, said:\n%s", listen, addr, got)
		}
	}
	if got := recordedAddress(t, location); got != "http://"+addr {
		t.Errorf("recorded address %q after a refused start, want the first server's, http://%s", got, addr)
	}
	if resp, err := http.Get(probeURL("http", addr)); err != nil {
		t.Errorf("the first server no longer answers: %v", err)
	} else {
		resp.Body.Close()
	}

	first.kill() // as a crash or a power loss ends it
	again, out := serveProgram(t, program, location, addr, "off")
	if err := again.serving(probeURL("http", addr)); err != nil {
		t.Fatalf("a start after a crash: %v", err)
	}
	again.kill()
	if strings.Contains(out.String(), "WARNING") {
		t.Errorf("a start after a crash warns:\n%s", out)
	}
}

// TestFailedStartKeepsTheAddress (1.3): a server that cannot have one of its
// ports leaves the address the competition was last served on as it was.
func TestFailedStartKeepsTheAddress(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the program and starts it")
	}
	program, location := programFile(t), t.TempDir()
	const before = "http://192.168.1.20:8080"
	s, err := store.Open(location, domain.New(nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMeta(context.Background(), lastMeta, before); err != nil {
		t.Fatal(err)
	}
	s.Close()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	for _, c := range []struct{ what, listen, feed string }{
		{"the clients' port", taken.Addr().String(), "off"},
		{"the feed's port", freeAddr(t), taken.Addr().String()},
	} {
		p, out := serveProgram(t, program, location, c.listen, c.feed)
		got := refused(t, p, out)
		if address := recordedAddress(t, location); address != before {
			t.Errorf("%s is taken: recorded address %q, want %q", c.what, address, before)
		}
		if strings.Contains(got, "WARNING") || strings.Contains(got, "clients open") {
			t.Errorf("%s is taken, and the server said:\n%s", c.what, got)
		}
	}
}

// TestAStartWithoutTheLock: a location whose lock cannot be asked for, as on a
// drive that knows none, is served all the same, with a warning.
func TestAStartWithoutTheLock(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the program and starts it")
	}
	location := t.TempDir()
	if err := os.Mkdir(filepath.Join(location, lockName), 0o755); err != nil {
		t.Fatal(err)
	}
	addr := freeAddr(t)
	p, out := serveProgram(t, programFile(t), location, addr, "off")
	if err := p.serving(probeURL("http", addr)); err != nil {
		t.Fatalf("a start without the lock: %v", err)
	}
	p.kill()
	if !strings.Contains(out.String(), "WARNING: could not make sure that no other server runs") {
		t.Errorf("a start without the lock does not warn:\n%s", out)
	}
}

// TestCommandsBesideAServer (1.11): a subcommand that changes the competition is
// refused beside a server, whose screens would not be told, and changes nothing;
// those that only read work beside it. Once the server was killed the first work
// again, and leave the location to the next server.
func TestCommandsBesideAServer(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the program and starts it")
	}
	program, dir := programFile(t), t.TempDir()
	location, file := filepath.Join(dir, "competition"), sampleCompetition(t)
	if said, code := runProgram(t, program, "import", "-location", location, file); code != 0 {
		t.Fatalf("the first import: exit %d\n%s", code, said)
	}
	// The same file again would change nothing even if it were taken.
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	corrected := filepath.Join(dir, "corrected.yaml")
	if err := os.WriteFile(corrected, bytes.Replace(src, []byte("Aiden Calloway"), []byte("Aidan Calloway"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	changing := [][]string{
		{"import", "-location", location, corrected},
		{"seats", "-location", location, "-ring", "ring-1", "-judges", "4"},
		{"setting", "-location", location, "all_around", "true"},
	}

	addr := freeAddr(t)
	server, _ := serveProgram(t, program, location, addr, "off")
	if err := server.serving(probeURL("http", addr)); err != nil {
		t.Fatalf("the server: %v", err)
	}
	before := lastSeq(t, location)
	for _, args := range changing {
		said, code := runProgram(t, program, args...)
		if code != 1 || !strings.Contains(said, "already") || !strings.Contains(said, "http://"+addr) {
			t.Errorf("tpz %s beside a server on %s: exit %d, want 1 and the server's address\n%s", args[0], addr, code, said)
		}
	}
	if after := lastSeq(t, location); after != before {
		t.Errorf("the log went from %d to %d entries by commands beside a server", before, after)
	}
	for _, args := range [][]string{
		{"verify", location},
		{"export", location, filepath.Join(dir, "backup.zip")},
		{"health-stats", "-location", location},
	} {
		if said, code := runProgram(t, program, args...); code != 0 {
			t.Errorf("tpz %s beside a server: exit %d\n%s", args[0], code, said)
		}
	}

	server.kill() // as a crash or a power loss ends it
	for _, args := range changing {
		if said, code := runProgram(t, program, args...); code != 0 || strings.Contains(said, "WARNING") {
			t.Errorf("tpz %s after the server was killed: exit %d\n%s", args[0], code, said)
		}
	}
	if after := lastSeq(t, location); after != before+int64(len(changing)) {
		t.Errorf("the log went from %d to %d entries by %d commands", before, after, len(changing))
	}
	again, _ := serveProgram(t, program, location, addr, "off")
	if err := again.serving(probeURL("http", addr)); err != nil {
		t.Errorf("a server straight after the commands: %v", err)
	}
}

// lastSeq is the number of the last entry in a location's log.
func lastSeq(t *testing.T, location string) int64 {
	t.Helper()
	s, err := store.Open(location, domain.New(nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seq, err := s.LastSeq(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

// TestACommandWithoutTheLock: a location whose lock cannot be asked for is
// changed all the same, with a warning.
func TestACommandWithoutTheLock(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the program and starts it")
	}
	location := t.TempDir()
	if err := os.Mkdir(filepath.Join(location, lockName), 0o755); err != nil {
		t.Fatal(err)
	}
	said, code := runProgram(t, programFile(t), "import", "-location", location, sampleCompetition(t))
	if code != 0 || !strings.Contains(said, "WARNING: could not make sure that no other server runs") {
		t.Errorf("an import without the lock: exit %d, want 0 and a warning\n%s", code, said)
	}
}

// TestLockLocation: the lock is given to one at a time, and to the next once it
// is let go of.
func TestLockLocation(t *testing.T) {
	location := t.TempDir()
	release, err := lockLocation(location)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := lockLocation(location); !errors.Is(err, errLocked) {
		if err == nil {
			again()
		}
		t.Errorf("a second lock beside the first: %v, want errLocked", err)
	}
	if _, err := os.ReadFile(filepath.Join(location, lockName)); err != nil {
		t.Errorf("the lock file cannot be copied while it is held: %v", err)
	}
	release()
	release, err = lockLocation(location)
	if err != nil {
		t.Fatalf("a lock after the first was let go of: %v", err)
	}
	release()
}

// TestACommandHoldsTheLocation: a subcommand that changes the competition holds
// the location until it has ended, so that no server starts beside it.
func TestACommandHoldsTheLocation(t *testing.T) {
	location := t.TempDir()
	_, _, _, done, err := openForCommand(location, "test")
	if err != nil {
		t.Fatal(err)
	}
	if release, err := lockLocation(location); !errors.Is(err, errLocked) {
		if err == nil {
			release()
		}
		t.Errorf("a lock beside a command: %v, want errLocked", err)
	}
	done()
	release, err := lockLocation(location)
	if err != nil {
		t.Fatalf("a lock after the command has ended: %v", err)
	}
	release()
}
