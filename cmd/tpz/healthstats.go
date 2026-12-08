package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"tpz/internal/health"
)

// healthStats measures a competition's health history (19.8) and proposes
// thresholds from it (task 48, D18). It reads the devices folder only and
// can run while the server does.
func healthStats(args []string) int {
	fs := flag.NewFlagSet("health-stats", flag.ContinueOnError)
	location := fs.String("location", "competition", "the competition location (a folder)")
	since := fs.Duration("since", 24*time.Hour, "how far back to measure")
	asJSON := fs.Bool("json", false, "print the summary as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	m, err := health.Open(*location, nil)
	if err != nil {
		return fail(err)
	}
	defer m.Close()
	s, err := m.Stats(time.Now().Add(-*since))
	if err != nil {
		return fail(err)
	}
	if *asJSON {
		b, _ := json.MarshalIndent(s, "", "  ")
		os.Stdout.Write(b)
		fmt.Println()
		return 0
	}
	fmt.Print(s.Render())
	return 0
}
