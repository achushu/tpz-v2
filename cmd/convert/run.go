package convert

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"tpz/internal/compfile"
)

// Program is one converter as a command: what the maintained converters
// differ in. The rest — the flags they share, a file per ring read in the
// order given, the notes, the output — is Run.
type Program struct {
	// Name is the program's name, as typed: "tpz-convert-pwc".
	Name string
	// Source is what the program converts, for the competition file's source
	// line: "PWC registration CSV".
	Source string
	// Usage is the arguments after the shared flags, for the usage line:
	// "ring1.csv ...".
	Usage string
	// Flags, when set, defines the program's own flags.
	Flags func(fs *flag.FlagSet)
	// File converts one input, the i-th on the command line, into b.
	File func(b *Builder, i int, path string, r io.Reader) error
}

// Run is a converter's main: it reads each file named in args into one
// competition file and writes that to stdout, or to the -out file. It
// returns the exit status: 0, 1 when a file could not be read, converted or
// written, 2 when the command line names no file or is not understood.
// What the converter noticed and left for `tpz check` to judge goes to
// stderr as notes.
func Run(p Program, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(p.Name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "competition name to put in the file")
	out := fs.String("out", "", "output file (default standard output)")
	if p.Flags != nil {
		p.Flags(fs)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintf(stderr, "usage: %s [-name N] [-out F] %s\n", p.Name, p.Usage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, err)
		return 1
	}
	b := NewBuilder("converted from " + p.Source + " by " + p.Name)
	if *name != "" {
		b.File.Competition = &compfile.Competition{Name: *name}
	}
	for i, path := range fs.Args() {
		f, err := os.Open(path)
		if err != nil {
			return fail(err)
		}
		err = p.File(b, i, path, f)
		f.Close()
		if err != nil {
			return fail(err)
		}
	}
	for _, problem := range b.Problems {
		fmt.Fprintln(stderr, "note:", problem)
	}
	if *out == "" {
		if err := b.Write(stdout); err != nil {
			return fail(err)
		}
		return 0
	}
	w, err := os.Create(*out)
	if err != nil {
		return fail(err)
	}
	if err := b.Write(w); err != nil {
		w.Close()
		return fail(err)
	}
	if err := w.Close(); err != nil {
		return fail(err)
	}
	return 0
}
