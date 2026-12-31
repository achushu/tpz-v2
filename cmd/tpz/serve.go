package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"

	"tpz/internal/backup"
	"tpz/internal/domain"
	"tpz/internal/folder"
	"tpz/internal/gateway"
	"tpz/internal/health"
	"tpz/internal/power"
	"tpz/internal/ring"
	"tpz/internal/store"
	"tpz/internal/tlscert"
	"tpz/internal/update"
	"tpz/web"
)

// Version is the application version, set at build time.
var Version = "dev"

// thresholdsMeta is the store meta key the organizer's health thresholds
// are kept under, so that they survive a restart (19.3).
const thresholdsMeta = "health_thresholds"

// serve runs the server over a competition location: store, ring runtime,
// health monitor, backups, gateway and the embedded client applications.
// It starts with no configuration (1.4): the location is created when
// missing, the address is printed with a scannable code (1.3), the
// organizer application is opened in the machine's browser, the system is
// asked not to sleep while it runs (22.3), and encryption is optional
// (21.5). One server runs over a location at a time (1.11).
//
// When the organizer applies an update package (1.9), serving stops as for
// an interrupt and the program hands over to the new version (handOver).
func serve(args []string) int {
	var next *handover
	code := serveOnce(args, &next)
	if next == nil {
		return code
	}
	return handOver(next)
}

// serveOnce serves until it is interrupted or an update is confirmed. In
// the second case it returns with everything closed and next set.
func serveOnce(args []string, next **handover) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	location := fs.String("location", "competition", "the competition location (a folder)")
	listen := fs.String("listen", ":8080", "address to listen on")
	feedListen := fs.String("feed-listen", ":8081", "address for the public feed's own listener (25.6); name an interface's address to bind to it, or \"off\" for none")
	useTLS := fs.Bool("tls", false, "serve the applications over HTTPS with a self-signed certificate kept in <location>/tls, generated on first use (21.5)")
	certFile := fs.String("cert", "", "serve over HTTPS with this certificate file (PEM); needs -key")
	keyFile := fs.String("key", "", "the private key for -cert (PEM)")
	noQR := fs.Bool("no-qr", false, "do not print the scannable code at start-up")
	noOpen := fs.Bool("no-open", false, "do not open the organizer application in this machine's browser at start-up")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ctx := context.Background()
	model := domain.New(nil, nil)
	// The lock comes before the store and is let go of after it: two servers
	// that opened a new location at once would both create its tables, and one
	// that is refused would hold the database open while it waits.
	release, err := claimLocation(ctx, *location)
	if err != nil {
		return fail(err)
	}
	defer release()
	s, err := store.Open(*location, model, nil)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	if err := os.MkdirAll(filepath.Join(*location, store.DevicesFolder), 0o755); err != nil {
		return fail(err)
	}
	mon, err := health.Open(*location, domain.Seating(s))
	if err != nil {
		return fail(err)
	}
	defer mon.Close()
	mon.ServerVersion = Version
	// Thresholds the organizer set earlier (19.3).
	if raw, _ := s.Meta(ctx, thresholdsMeta); raw != "" {
		var th health.Thresholds
		if json.Unmarshal([]byte(raw), &th) == nil && th.HeartbeatInterval > 0 {
			mon.SetThresholds(th)
		}
	}

	// Encryption (21.5): a supplied certificate, or a self-signed one kept
	// in the location, generated for the machine's addresses.
	var tlsConfig *tls.Config
	switch {
	case *certFile != "" || *keyFile != "":
		if *certFile == "" || *keyFile == "" {
			return fail(fmt.Errorf("-cert and -key go together"))
		}
		pair, err := tls.LoadX509KeyPair(*certFile, *keyFile)
		if err != nil {
			return fail(fmt.Errorf("certificate: %w", err))
		}
		tlsConfig = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	case *useTLS:
		cert, key, created, err := tlscert.Ensure(filepath.Join(*location, "tls"), lanIPs())
		if err != nil {
			return fail(fmt.Errorf("certificate: %w", err))
		}
		pair, err := tls.LoadX509KeyPair(cert, key)
		if err != nil {
			return fail(fmt.Errorf("certificate: %w", err))
		}
		tlsConfig = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
		if created {
			fmt.Printf("generated a self-signed certificate in %s; devices will ask once whether to trust it\n", filepath.Join(*location, "tls"))
		}
	}
	scheme := "http"
	if tlsConfig != nil {
		scheme = "https"
	}

	// Both ports are taken before anything is recorded or announced. The public
	// feed has a listener of its own, so that it can be firewalled apart from
	// the judging applications (25.6).
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return fail(err)
	}
	var feedLn net.Listener
	if *feedListen != "" && *feedListen != "off" {
		if feedLn, err = net.Listen("tcp", *feedListen); err != nil {
			return fail(fmt.Errorf("feed listener: %w", err))
		}
	}
	g := gateway.New(s, model, mon)
	g.Version = Version
	addrs := newAddresses(s, g, scheme, ln.Addr().String())
	g.Static = web.Handler(Version, func() bool { return g.Compression().Files })
	// The program can be updated from the organizer application when it runs
	// from an installation (1.9); a build in a source checkout is not one.
	updates := make(chan string, 1)
	exe, _ := os.Executable()
	install := update.InstallOf(exe)
	if install != "" {
		g.Install = install
		g.OnUpdate = func(zip string) {
			select {
			case updates <- zip:
			default:
			}
		}
	}
	adv := ring.New(s, model, nil)
	// The head judge is shown the count down to a pending advance (5.12): the
	// gateway reads it from the ring runtime, and is told when one is armed.
	g.Advance = adv.Due
	adv.OnArmed = g.RefreshRing
	if err := adv.Start(ctx); err != nil {
		return fail(err)
	}
	// The address given out (1.3), and the start-up warning when it changed.
	// It is recorded here because nothing below can stop the start any more.
	addrs.start(ctx)
	g.OnRestore = func() {
		if err := adv.Start(ctx); err != nil {
			g.Logf("after restore: %v", err)
		}
		addrs.start(ctx)
	}
	g.OnThresholds = func(th health.Thresholds) {
		b, _ := json.Marshal(th)
		s.SetMeta(ctx, thresholdsMeta, string(b))
	}

	// Backups (17.5) follow the competition's settings; the readiness
	// check reports them.
	backups := backup.New(s)
	backups.Logf = g.Logf
	// A scheduled backup carries the health history at a sample a minute.
	backups.Thin = health.ThinCopy
	g.Backups = backups

	// The system is asked not to sleep while the competition is open
	// (22.3); the readiness check reports the hold and mains power.
	hold := power.Inhibit("Ten Point Zero is serving a competition")
	defer hold.Release()

	g.Checks = health.DefaultServerChecks{
		Location: *location, Addresses: addrs.check, Backups: backups, Probe: folder.NewProbe(),
		Power:     func() (bool, bool, bool) { mains, known := power.OnMains(); return mains, known, hold.Held() },
		FreeBytes: freeBytes,
	}

	var name string
	seq, _ := s.LastSeq(ctx)
	s.Read(ctx, func(tx *sql.Tx) error {
		if c, _ := domain.GetCompetition(tx); c != nil {
			name = c.Name
		}
		return nil
	})
	if name == "" {
		name = "(no competition yet)"
	}
	address := g.Address()
	fmt.Printf("Ten Point Zero %s serving %q from %s\n  clients open: %s\n", Version, name, *location, address)
	for _, a := range addrs.offered() {
		if a.Address != address {
			fmt.Printf("  also: %s\n", a.Address)
		}
	}
	if seq == 0 {
		fmt.Printf("  the location is empty: import a competition file in the organizer application, or restore a\n  backup there at first start or with: tpz restore <file.zip> %s\n", *location)
	}
	if !hold.Held() {
		fmt.Println("  this platform could not be asked not to sleep: disable sleep in the power settings (22.3)")
	}
	if !*noQR {
		fmt.Println(qrText(address))
	}
	// The operator's page opens by itself on the server machine. The listener
	// is already accepting, so the page loads as soon as serving starts.
	if !*noOpen {
		operator := address + "/admin"
		if err := openBrowser(operator); err != nil {
			fmt.Printf("  could not open a browser (%v); open %s yourself\n", err, operator)
		} else {
			fmt.Printf("  opened the organizer application: %s\n", operator)
		}
	}

	srv := &http.Server{Handler: g.Handler(), ReadHeaderTimeout: 10 * time.Second, TLSConfig: tlsConfig}
	// The feed stays plain HTTP: a relay cannot verify a self-signed
	// certificate it has never seen.
	var feedSrv *http.Server
	if feedLn != nil {
		feedSrv = &http.Server{Handler: g.FeedHandler(), ReadHeaderTimeout: 10 * time.Second}
		fmt.Printf("  public feed (relays): %s/feed\n", serveAddress("http", feedLn.Addr().String()))
		go feedSrv.Serve(feedLn)
	}
	quit := make(chan struct{})
	var ticking sync.WaitGroup
	ticking.Add(1)
	go func() {
		defer ticking.Done()
		t := time.NewTicker(mon.Thresholds().HeartbeatInterval)
		defer t.Stop()
		for {
			select {
			case <-quit:
				return
			case <-t.C:
				g.Tick()
			}
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	// stopped carries the update package to hand over to, or "" for an
	// interrupt, once the requests in flight have been answered.
	stopped := make(chan string, 1)
	go func() {
		var zip string
		select {
		case <-stop:
		case zip = <-updates:
		}
		shutdown, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if feedSrv != nil {
			feedSrv.Shutdown(shutdown)
		}
		srv.Shutdown(shutdown)
		stopped <- zip
	}()
	if tlsConfig != nil {
		err = srv.ServeTLS(ln, "", "")
	} else {
		err = srv.Serve(ln)
	}
	if err != nil && err != http.ErrServerClosed {
		return fail(err)
	}
	// Serve returns when the shutdown begins. Everything that reads the
	// store ends before the store closes: the requests in flight, the tick,
	// the pending advances and the devices' connections. An exiting program
	// would not need this care; one that hands over lives on.
	zip := <-stopped
	close(quit)
	ticking.Wait()
	// A backup being written stops reading the store, and is waited for no
	// longer than this: one held by its drive would hold a hand-over.
	backups.Close(5 * time.Second)
	adv.Stop()
	g.Close()
	if zip == "" {
		fmt.Println("stopped")
		return 0
	}
	abs, err := filepath.Abs(*location)
	if err != nil {
		abs = *location
	}
	h := &handover{install: install, zip: zip, location: abs, args: append([]string{"serve"}, args...), probe: probeURL(scheme, ln.Addr().String())}
	if _, port, _ := net.SplitHostPort(*listen); port == "0" {
		h.probe = "" // the next server chooses its own port
	}
	*next = h
	return 0
}

// alreadyServed is why a second server over a location, or a subcommand that
// would change the competition beside a server, is refused (1.11), with the
// address the server recorded, when that can be read.
func alreadyServed(ctx context.Context, location string) error {
	var address string
	if s, err := store.Open(location, domain.New(nil, nil), nil); err == nil {
		address, _ = s.Meta(ctx, lastMeta)
		s.Close()
	}
	if address == "" {
		return fmt.Errorf("%w in %s; stop it first", errLocked, location)
	}
	return fmt.Errorf("%w in %s: use it at %s/admin, or stop it first", errLocked, location, address)
}

// qrText renders the address as a scannable code for the terminal (1.3).
func qrText(address string) string {
	q, err := qrcode.New(address, qrcode.Medium)
	if err != nil {
		return ""
	}
	return q.ToSmallString(false)
}
