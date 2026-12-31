// Command tpz is the Ten Point Zero v2 program: it serves a competition,
// validates ruleset definitions and competition files, and exports, restores
// and verifies competition locations, runs as a relay for the public feed
// (Requirement 25), updates an installation of itself (1.8), and sets the
// organizer's password for one who has lost it (21.8).
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"tpz/internal/catalog"
	"tpz/internal/compfile"
	"tpz/internal/domain"
	"tpz/internal/ruleset"
	"tpz/internal/store"
	"tpz/internal/yamldoc"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "validate":
		os.Exit(validate(os.Args[2:]))
	case "check":
		os.Exit(check(os.Args[2:]))
	case "schema":
		switch {
		case len(os.Args) == 2 || os.Args[2] == "ruleset":
			os.Stdout.Write(ruleset.SchemaJSON())
		case os.Args[2] == "competition":
			os.Stdout.Write(compfile.SchemaJSON())
		default:
			usage()
			os.Exit(2)
		}
	case "rulesets":
		os.Exit(rulesets())
	case "serve":
		os.Exit(serve(os.Args[2:]))
	case "relay":
		os.Exit(relayMode(os.Args[2:]))
	case "import":
		os.Exit(importFile(os.Args[2:]))
	case "seats":
		os.Exit(seats(os.Args[2:]))
	case "setting":
		os.Exit(setting(os.Args[2:]))
	case "passwd":
		os.Exit(passwd(os.Args[2:]))
	case "export":
		os.Exit(export(os.Args[2:]))
	case "restore":
		os.Exit(restore(os.Args[2:]))
	case "verify":
		os.Exit(verify(os.Args[2:]))
	case "health-stats":
		os.Exit(healthStats(os.Args[2:]))
	case "update":
		os.Exit(updateCommand(os.Args[2:]))
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  tpz serve [-location <folder>] [-listen <addr>] [-feed-listen <addr>|off]
            [-tls | -cert <file> -key <file>] [-no-qr] [-no-open]
                                      serve a competition location to clients (default folder
                                      "competition", address :8080) and the public feed to relays
                                      on its own listener (default :8081); -tls serves the
                                      applications over HTTPS with a self-signed certificate kept
                                      in the location, -cert/-key with a supplied one; the
                                      organizer application opens in this machine's browser
                                      unless -no-open is given
  tpz relay [-config relay.yaml] [-feed <url>] [-key <relay key>] [-listen <addr>]
            [-interval 2s] [-stale 30s] [-copy relay-feed.json]
                                      run as a relay: fetch the feed and serve the public results
                                      application to viewers from a local copy (no judging)
  tpz import [-location <folder>] [-continue] <file.yaml>
                                      import a competition file into a location (all records or none;
                                      -continue imports the valid records when some are invalid);
                                      refused while a server runs over the location
  tpz seats [-location <folder>] -ring <key> [-judges N] [-timekeeper=false]
                                      set a ring's judge seats and timekeeper seat; refused while a
                                      server runs over the location
  tpz setting [-location <folder>] <key> <value>
                                      change one competition setting (the value is JSON or text);
                                      refused while a server runs over the location
  tpz passwd [-location <folder>] [<name>]
                                      set a new password for the organizer account (the only one,
                                      unless named) without the current one, and end its sessions;
                                      the password is typed twice without being shown, or read as
                                      one line of standard input, and the server may be running
  tpz validate <definition.yaml>...   check ruleset definitions, including their worked examples,
                                      reporting each problem with its location
  tpz check <file.yaml>... [-ruleset <definition.yaml>]...
                                      validate competition files with no competition open, against the
                                      shipped rulesets and any definitions given, reporting each problem
                                      with its location and record
  tpz rulesets                        list the ruleset definitions shipped in this program
  tpz schema [ruleset|competition]    print the JSON Schema for ruleset definitions or competition files
  tpz export <location> <file.zip>    write a competition log file (backup) of the competition
                                      in a location, without stopping a server using it
  tpz restore <file.zip> <location>   recreate a competition from a log file into an empty location
  tpz verify <location>               rebuild the state from the log and compare it with the stored state
  tpz health-stats [-location <folder>] [-since 24h] [-json]
                                      measure the device health history and propose thresholds
                                      from it (the rehearsal's measurement, D18)
  tpz update [-location <folder>] <installation>
                                      run from an unpacked update package, with the server stopped:
                                      bring the installation in that folder to this program's
                                      version, keeping the version it had (a running server is
                                      updated from the organizer application's About page instead)
  tpz update -rollback [<installation>]
                                      put back the version kept from before the last update, in
                                      this program's own installation unless another is named`)
}

func export(args []string) int {
	if len(args) != 2 {
		usage()
		return 2
	}
	ctx := context.Background()
	s, err := store.Open(args[0], domain.New(nil, nil), nil)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	info := store.ExportInfo{Program: "tpz"}
	name, err := competitionName(ctx, s)
	if err != nil {
		return fail(err)
	}
	info.Competition = name
	m, err := s.ExportFile(ctx, args[1], info)
	if err != nil {
		return fail(err)
	}
	fmt.Printf("wrote %s: %q, %d log entries\n", args[1], m.Competition, m.LastSeq)
	return 0
}

func restore(args []string) int {
	if len(args) != 2 {
		usage()
		return 2
	}
	m, err := store.Restore(context.Background(), args[0], args[1], domain.New(nil, nil))
	if err != nil {
		return fail(err)
	}
	fmt.Printf("restored %q (%d log entries, exported %s) into %s\n", m.Competition, m.LastSeq, m.ExportedAt.Local().Format("2006-01-02 15:04"), args[1])
	return 0
}

func verify(args []string) int {
	if len(args) != 1 {
		usage()
		return 2
	}
	ctx := context.Background()
	s, err := store.Open(args[0], domain.New(nil, nil), nil)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	if err := s.Verify(ctx); err != nil {
		return fail(err)
	}
	seq, _ := s.LastSeq(ctx)
	fmt.Printf("ok   %s: state follows from its %d log entries\n", args[0], seq)
	return 0
}

// openForCommand opens a location for a subcommand that issues a command,
// with the request to issue it as. What names the command in the request's
// identifier, which is fresh each time: a corrected file imported from the
// same path, or a value set back to an earlier one, is a new command and not
// a retry of the first (2.6, 16.6).
//
// The location is claimed as a server claims it, so that the command is refused
// beside a running server, whose screens would not be told of the change
// (1.11). The caller calls done at its end, which closes the store and lets go
// of the location.
func openForCommand(location, what string) (s *store.Store, model *domain.Model, req domain.Request, done func(), err error) {
	release, err := claimLocation(context.Background(), location)
	if err != nil {
		return nil, nil, req, nil, err
	}
	model = domain.New(nil, nil)
	s, err = store.Open(location, model, nil)
	if err != nil {
		release()
		return nil, nil, req, nil, err
	}
	req = domain.Request{ID: what + "/" + model.NewID(), Actor: store.Actor{Kind: store.ActorUser, ID: "command-line"}}
	return s, model, req, func() {
		s.Close()
		release()
	}, nil
}

func competitionName(ctx context.Context, s *store.Store) (string, error) {
	var name string
	err := s.Read(ctx, func(tx *sql.Tx) error {
		c, err := domain.GetCompetition(tx)
		if c != nil {
			name = c.Name
		}
		return err
	})
	return name, err
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, err)
	return 1
}

// printProblem prints one problem of a file that validate or check read, in
// the form an editor follows to the place: "file:line:column: path: message",
// without the position or the path where the problem has none.
func printProblem(file string, p yamldoc.Problem) {
	if p.Line > 0 {
		fmt.Printf("%s:%d:%d: ", file, p.Line, p.Column)
	} else {
		fmt.Printf("%s: ", file)
	}
	if p.Path != "" {
		fmt.Printf("%s: ", p.Path)
	}
	fmt.Println(p.Message)
}

func validate(files []string) int {
	if len(files) == 0 {
		usage()
		return 2
	}
	status := 0
	for _, f := range files {
		def, err := catalog.LoadFile(f)
		if err == nil {
			fmt.Printf("ok   %s  (%s v%d, %d examples)\n", f, def.ID, def.Version, len(def.Examples))
			continue
		}
		status = 1
		var ps ruleset.Problems
		if !errors.As(err, &ps) {
			fmt.Printf("%s: %v\n", f, err)
			continue
		}
		for _, p := range ps {
			printProblem(f, p)
		}
	}
	return status
}

func check(args []string) int {
	var files []string
	var extra []*ruleset.Definition
	for i := 0; i < len(args); i++ {
		if args[i] == "-ruleset" && i+1 < len(args) {
			def, err := catalog.LoadFile(args[i+1])
			if err != nil {
				fmt.Printf("%s: %v\n", args[i+1], err)
				return 1
			}
			extra = append(extra, def)
			i++
			continue
		}
		files = append(files, args[i])
	}
	if len(files) == 0 {
		usage()
		return 2
	}
	ctx, err := compfile.NewStandalone(extra...)
	if err != nil {
		return fail(err)
	}
	status := 0
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			fmt.Printf("%s: %v\n", f, err)
			status = 1
			continue
		}
		file, ps := compfile.Check(src, ctx)
		if len(ps) == 0 {
			fmt.Printf("ok   %s  (%d rings, %d competitors, %d events, %d entries)\n", f, len(file.Rings), len(file.Competitors), len(file.Events), len(file.Entries))
			continue
		}
		status = 1
		for _, p := range ps {
			printProblem(f, p.Problem)
		}
	}
	return status
}

func rulesets() int {
	defs, err := catalog.Shipped()
	for _, d := range defs {
		fmt.Printf("%-16s v%d  %s (%s %s), %d examples\n", d.ID, d.Version, d.Name, d.Authority, d.Edition, len(d.Examples))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
