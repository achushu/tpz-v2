package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"tpz/internal/importer"
)

// importFile imports a competition file into a location through the task 11
// pipeline (2.2, 2.4): the preview is planned and applied as one batch, all
// records or none. The organizer's import screen (task 36) shows the preview
// first; this command applies it directly for setup from the command line
// and for the scripted scenarios.
func importFile(args []string) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	location := fs.String("location", "competition", "the competition location (a folder)")
	cont := fs.Bool("continue", false, "import the valid records when some are invalid")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		usage()
		return 2
	}
	src, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	ctx := context.Background()
	s, model, req, done, err := openForCommand(*location, "import/"+fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	defer done()
	preview, _, err := importer.Apply(ctx, s, model, req, src, importer.Options{ContinueWithErrors: *cont})
	if preview != nil {
		for _, p := range preview.Problems {
			fmt.Fprintln(os.Stderr, p)
		}
	}
	if err != nil {
		return fail(err)
	}
	fmt.Printf("imported %s: %d created, %d changed, %d unchanged\n", fs.Arg(0), preview.Counts[importer.Create], preview.Counts[importer.Change], preview.Counts[importer.Skip])
	// What the import left for the organizer to decide (2.6, 2.8, 13.4).
	for _, it := range preview.Items {
		if it.Action == importer.Conflict {
			fmt.Printf("not imported, %s %s: %s\n", it.Kind, it.Key, it.Reason)
		}
	}
	return 0
}
