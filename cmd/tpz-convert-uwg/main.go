// Command tpz-convert-uwg turns UWG ring text files with nandu lines, one
// per ring, into one competition file (design §8.5, task 37).
//
//	tpz-convert-uwg [-name "Competition"] [-out roster.yaml] ring1.txt ring2.txt...
//
// The first line of each file names the ring; the ring's key comes from
// the file name. Check the result with `tpz check roster.yaml`.
package main

import (
	"io"
	"os"

	"tpz/cmd/convert"
)

func main() {
	os.Exit(convert.Run(convert.Program{
		Name:   "tpz-convert-uwg",
		Source: "UWG ring text",
		Usage:  "ring1.txt ...",
		File: func(b *convert.Builder, _ int, path string, r io.Reader) error {
			return convert.UWG(b, convert.RingKeyFromFile(path), r, path)
		},
	}, os.Args[1:], os.Stdout, os.Stderr))
}
