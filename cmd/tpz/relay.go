package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"tpz/internal/relay"
	"tpz/web"
)

// relayMode runs the program as a relay (Requirement 25.8–25.13, design
// §10.2): it fetches the public feed from the scoring server and serves the
// public results application to its own clients from a local copy. It opens
// no store and offers no judging or management.
func relayMode(args []string) int {
	fs := flag.NewFlagSet("relay", flag.ContinueOnError)
	configPath := fs.String("config", "relay.yaml", "the relay's configuration file (YAML); flags override it")
	feedAddr := fs.String("feed", "", "the server's feed address, such as http://10.0.0.5:8081/feed")
	key := fs.String("key", "", "the relay key the organizer issued")
	listen := fs.String("listen", "", "public address to serve on (default :8082); name an interface's address to bind to it")
	interval := fs.Duration("interval", 0, "how often to check the feed (default 2s)")
	stale := fs.Duration("stale", 0, "mark the copy stale when older than this (default 30s)")
	copyPath := fs.String("copy", "", "file for the local copy of the feed (default relay-feed.json)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := relay.LoadConfig(*configPath)
	if err != nil {
		return fail(err)
	}
	if *feedAddr != "" {
		cfg.Feed = *feedAddr
	}
	if *key != "" {
		cfg.Key = *key
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	if *interval > 0 {
		cfg.Interval = *interval
	}
	if *stale > 0 {
		cfg.Stale = *stale
	}
	if *copyPath != "" {
		cfg.Copy = *copyPath
	}
	if err := cfg.Validate(); err != nil {
		return fail(err)
	}
	var r *relay.Relay
	r = relay.New(cfg, web.RelayHandler(Version, func() bool { return r.Compress() }))
	r.Logf = func(format string, a ...any) {
		fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05 ")+format+"\n", a...)
	}
	if err := r.Load(); err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: the local copy could not be read and is ignored: %v\n", err)
	} else if st := r.Status(); st.Fetched != nil {
		fmt.Printf("local copy: revision %d fetched %s\n", st.Revision, st.Fetched.Local().Format("2006-01-02 15:04:05"))
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	fmt.Printf("Ten Point Zero %s relay: feed %s every %s, stale after %s, copy %s\n  viewers open: %s\n", Version, cfg.Feed, cfg.Interval, cfg.Stale, cfg.Copy, serveAddress("http", ln.Addr().String()))
	for _, a := range lanAddresses("http", ln.Addr().String()) {
		fmt.Printf("  also: %s\n", a)
	}
	srv := &http.Server{Handler: r.Handler(), ReadHeaderTimeout: 10 * time.Second}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	go func() {
		<-stop
		cancel()
		shutdown, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		srv.Shutdown(shutdown)
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return fail(err)
	}
	fmt.Println("stopped")
	return 0
}
