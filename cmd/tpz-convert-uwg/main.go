// Command tpz-convert-uwg turns UWG ring text files with nandu lines, one
// per ring, into one competition file (design §8.5, task 37).
//
//	tpz-convert-uwg [-name "Competition"] [-out roster.yaml] ring1.txt ring2.txt...
//
// The first line of each file names the ring; the ring's key comes from
// the file name. Check the result with `tpz check roster.yaml`.
package main

import (
	"flag"
	"fmt"
	"os"

	"tpz/cmd/convert"
	"tpz/internal/compfile"
)

func main() {
	name := flag.String("name", "", "competition name to put in the file")
	out := flag.String("out", "", "output file (default standard output)")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: tpz-convert-uwg [-name N] [-out F] ring1.txt ...")
		os.Exit(2)
	}
	b := convert.NewBuilder("converted from UWG ring text by tpz-convert-uwg")
	if *name != "" {
		b.File.Competition = &compfile.Competition{Name: *name}
	}
	for _, path := range flag.Args() {
		f, err := os.Open(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		err = convert.UWG(b, convert.RingKeyFromFile(path), f, path)
		f.Close()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	for _, p := range b.Problems {
		fmt.Fprintln(os.Stderr, "note:", p)
	}
	w := os.Stdout
	if *out != "" {
		var err error
		if w, err = os.Create(*out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer w.Close()
	}
	if err := b.Write(w); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
