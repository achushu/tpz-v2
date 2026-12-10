// Command tpz-convert-pwc turns PWC registration CSV files, one per ring in
// running order, into one competition file (design §8.5, task 37).
//
//	tpz-convert-pwc [-name "Competition"] [-out roster.yaml] ring1.csv ring2.csv...
//
// Each file becomes a ring named after the file unless -rings gives names in
// order ("Blue,Green"). Check the result with `tpz check roster.yaml`.
package main

import (
	"flag"
	"io"
	"os"
	"strings"

	"tpz/cmd/convert"
)

func main() {
	var rings string
	os.Exit(convert.Run(convert.Program{
		Name:   "tpz-convert-pwc",
		Source: "PWC registration CSV",
		Usage:  "[-rings A,B] ring1.csv ...",
		Flags: func(fs *flag.FlagSet) {
			fs.StringVar(&rings, "rings", "", "ring names in file order, comma-separated (default: the file names)")
		},
		File: func(b *convert.Builder, i int, path string, r io.Reader) error {
			ringName := convert.RingKeyFromFile(path)
			if names := strings.Split(rings, ","); i < len(names) && strings.TrimSpace(names[i]) != "" {
				ringName = strings.TrimSpace(names[i])
			}
			return convert.PWC(b, convert.RingKeyFromFile(path), ringName, r, path)
		},
	}, os.Args[1:], os.Stdout, os.Stderr))
}
