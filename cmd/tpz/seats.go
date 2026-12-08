package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// seats sets a ring's judge seats and timekeeper seat from the command line
// (4.2), for setup before the organizer's seats screen (task 38) exists and
// for the scripted scenarios. Layouts are proposed from the rulesets' panel
// sizes as usual (4.3).
func seats(args []string) int {
	fs := flag.NewFlagSet("seats", flag.ContinueOnError)
	location := fs.String("location", "competition", "the competition location (a folder)")
	ringKey := fs.String("ring", "", "the ring's key")
	judges := fs.Int("judges", 5, "number of judge seats")
	timekeeper := fs.Bool("timekeeper", true, "whether the ring has a timekeeper seat")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *ringKey == "" {
		usage()
		return 2
	}
	ctx := context.Background()
	model := domain.New(nil, nil)
	s, err := store.Open(*location, model, nil)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	var ringID string
	s.Read(ctx, func(tx *sql.Tx) error {
		rings, _ := domain.ListRings(tx)
		for _, r := range rings {
			if r.Key == *ringKey {
				ringID = r.ID
			}
		}
		return nil
	})
	if ringID == "" {
		return fail(fmt.Errorf("no ring with key %q", *ringKey))
	}
	// A fresh identifier each time: the same seats asked for again, or a
	// return to an earlier count, is a new command and not a retry (16.6).
	req := domain.Request{ID: fmt.Sprintf("seats/%s/%d/%v/%s", *ringKey, *judges, *timekeeper, model.NewID()), Actor: store.Actor{Kind: store.ActorUser, ID: "command-line"}}
	if _, err := model.Do(ctx, s, req, &domain.RingSeats{Ring: ringID, Judges: *judges, Timekeeper: *timekeeper}); err != nil {
		return fail(err)
	}
	fmt.Printf("ring %s: %d judge seats, timekeeper %v\n", *ringKey, *judges, *timekeeper)
	return 0
}
