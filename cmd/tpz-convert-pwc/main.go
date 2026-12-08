// Command tpz-convert-pwc turns PWC registration CSV files, one per ring in
// running order, into one competition file (design §8.5, task 37).
//
//	tpz-convert-pwc [-name "Competition"] [-out roster.yaml] ring1.csv ring2.csv...
//
// Each file becomes a ring named after the file unless -ring gives names in
// order ("Blue,Green"). Check the result with `tpz check roster.yaml`.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"tpz/cmd/convert"
	"tpz/internal/compfile"
)

func main() {
	name := flag.String("name", "", "competition name to put in the file")
	out := flag.String("out", "", "output file (default standard output)")
	rings := flag.String("rings", "", "ring names in file order, comma-separated (default: the file names)")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: tpz-convert-pwc [-name N] [-out F] [-rings A,B] ring1.csv ...")
		os.Exit(2)
	}
	b := convert.NewBuilder("converted from PWC registration CSV by tpz-convert-pwc")
	if *name != "" {
		b.File.Competition = &compfile.Competition{Name: *name}
	}
	names := strings.Split(*rings, ",")
	for i, path := range flag.Args() {
		f, err := os.Open(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		ringName := convert.RingKeyFromFile(path)
		if i < len(names) && strings.TrimSpace(names[i]) != "" {
			ringName = strings.TrimSpace(names[i])
		}
		err = convert.PWC(b, convert.RingKeyFromFile(path), ringName, f, path)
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
