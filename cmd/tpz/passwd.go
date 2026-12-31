package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"tpz/internal/auth"
	"tpz/internal/domain"
	"tpz/internal/store"
)

// passwd sets a new password for the organizer's account without the current
// one (21.8), for an organizer who has forgotten it or thinks somebody else
// has it. It grants nothing new: whoever can run it against a location can
// open the location's store, and the server machine is where the program is
// trusted already (21.7). No client is offered it.
//
// The password is never an argument, which a shell's history and the list of
// processes would keep: at a console it is typed twice without being shown,
// and otherwise one line is read from standard input. Any password will do
// but an empty one, which the sign-in page does not send. Every session of the
// account ends, so whoever held the old password is signed out. The server
// may be running: it closes the connections of the sessions that ended at
// its next tick, and the sign-in checks the new password from then on.
func passwd(args []string) int {
	return passwdFrom(args, os.Stdin, os.Stdout, os.Stderr)
}

// passwdFrom is passwd reading the password from in, saying the outcome on
// out and asking on ask.
func passwdFrom(args []string, in *os.File, out, ask io.Writer) int {
	fs := flag.NewFlagSet("passwd", flag.ContinueOnError)
	location := fs.String("location", "competition", "the competition location (a folder)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		usage()
		return 2
	}
	// Opening a location creates it: a mistyped folder must not become one.
	if _, err := os.Stat(filepath.Join(*location, store.DatabaseFile)); err != nil {
		return fail(fmt.Errorf("%s holds no competition", *location))
	}
	ctx := context.Background()
	s, err := store.Open(*location, domain.New(nil, nil), nil)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	// The account first, so that it is named before anything is typed and a
	// forgotten name is told here.
	var account string
	err = s.Read(ctx, func(tx *sql.Tx) error {
		var err error
		account, err = auth.Account(tx, fs.Arg(0))
		return err
	})
	if errors.Is(err, auth.ErrFirstStart) {
		return fail(errors.New("no organizer account exists yet; it is set on the first-start page of the organizer application"))
	}
	if err != nil {
		return fail(err)
	}
	password, err := newPassword(in, ask, account)
	if err != nil {
		return fail(err)
	}
	if password == "" {
		return fail(errors.New("no password was given; nothing was changed"))
	}
	ended, err := auth.Reset(ctx, s, account, password)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "the password of the account %q is changed; %d of its sessions ended\n", account, ended)
	return 0
}

// newPassword reads the new password: typed twice without being shown when
// in is a console, one line otherwise (a pipe or a file, for a script).
func newPassword(in *os.File, ask io.Writer, account string) (string, error) {
	fd := int(in.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	typed := func(prompt string) (string, error) {
		fmt.Fprint(ask, prompt)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(ask)
		return string(b), err
	}
	first, err := typed(fmt.Sprintf("New password for the account %q: ", account))
	if err != nil {
		return "", err
	}
	second, err := typed("The same again: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("the two are not the same; nothing was changed")
	}
	return first, nil
}
