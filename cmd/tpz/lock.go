package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// lockName is the file in a competition location whose lock says that a server
// runs over it, or a subcommand that changes the competition (1.11). The lock
// counts, never the file: the operating system lets go of a lock when its
// program ends, however it ends, and the file stays behind, empty.
const lockName = "serving.lock"

// claimLocation makes a location's folder if it is missing and takes its lock,
// for a program that serves the location or changes it.
func claimLocation(ctx context.Context, location string) (release func(), err error) {
	if err := os.MkdirAll(location, 0o755); err != nil {
		return nil, err
	}
	release, err = lockLocation(location)
	switch {
	case errors.Is(err, errLocked):
		return nil, alreadyServed(ctx, location)
	case err != nil:
		// A drive that knows no locks does not keep a competition from starting.
		fmt.Fprintf(os.Stderr, "WARNING: could not make sure that no other server runs over this competition: %v\n", err)
		return func() {}, nil
	}
	return release, nil
}

// errLocked is lockFile's answer when the lock is held already.
var errLocked = errors.New("a server is already running over the competition")

// lockLocation takes the lock of a location, and answers errLocked when another
// program holds it, a server or a subcommand that changes the competition. It
// asks for 3 seconds: a system may let go of the lock of a killed program a
// moment late, and an update starts the previous version straight after killing
// the new one.
func lockLocation(location string) (release func(), err error) {
	f, err := os.OpenFile(filepath.Join(location, lockName), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if err = lockFile(f); err == nil {
			// The lock goes with the file, which the garbage collector would
			// close if release did not refer to it.
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, errLocked) || time.Now().After(deadline) {
			f.Close()
			return nil, err
		}
	}
}
