package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// setting changes one competition setting from the command line (1.4): the
// value is JSON (true, 8, "red"), or text when it is not valid JSON. A join
// code is always text, so 4821 is the code "4821"; null removes it. The
// organizer's settings screen (Phase 6) does the same through the browser.
func setting(args []string) int {
	fs := flag.NewFlagSet("setting", flag.ContinueOnError)
	location := fs.String("location", "competition", "the competition location (a folder)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		usage()
		return 2
	}
	key, raw := fs.Arg(0), fs.Arg(1)
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		value = raw
	}
	if _, text := value.(string); key == domain.SettingJoinCode && value != nil && !text {
		value = raw
	}
	ctx := context.Background()
	model := domain.New(nil, nil)
	s, err := store.Open(*location, model, nil)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	// A fresh identifier each time: setting a value back to an earlier one
	// is a new command and not a retry of the first (16.6).
	req := domain.Request{ID: fmt.Sprintf("setting/%s/%s/%s", key, raw, model.NewID()), Actor: store.Actor{Kind: store.ActorUser, ID: "command-line"}}
	if _, err := model.Do(ctx, s, req, &domain.CompetitionUpdate{Settings: domain.Settings{key: value}}); err != nil {
		return fail(err)
	}
	fmt.Printf("%s = %v\n", key, value)
	return 0
}
