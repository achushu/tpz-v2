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
	"strings"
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
// (21.5).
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
	s, err := store.Open(*location, model, nil)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	if err := os.MkdirAll(filepath.Join(*location, store.DevicesFolder), 0o755); err != nil {
		return fail(err)
	}
	mon, err := health.Open(*location, func(device string) (bool, string, string) {
		var seat *domain.Seat
		s.Read(ctx, func(tx *sql.Tx) error { seat, _ = domain.SeatOfDevice(tx, device); return nil })
		if seat == nil {
			return false, "", ""
		}
		return true, seat.Label(), seat.RingID
	})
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

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return fail(err)
	}
	address := serveAddress(scheme, ln.Addr().String())
	g := gateway.New(s, model, mon)
	g.Address, g.Version = address, Version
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
	g.OnRestore = func() {
		if err := adv.Start(ctx); err != nil {
			g.Logf("after restore: %v", err)
		}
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

	// The start-up address warning (1.3).
	last, _ := s.Meta(ctx, "last_address")
	last = withoutDefaultPort(last) // earlier versions recorded the port always
	if last != "" && last != address {
		fmt.Fprintf(os.Stderr, "WARNING: this competition was last served on %s and is now on %s; devices hold their identity per address and will need to be seated again\n", last, address)
	}
	s.SetMeta(ctx, "last_address", address)
	g.Checks = health.DefaultServerChecks{
		Location: *location, LastAddress: last, Address: address, Backups: backups, Probe: folder.NewProbe(),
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
	fmt.Printf("Ten Point Zero %s serving %q from %s\n  clients open: %s\n", Version, name, *location, address)
	for _, a := range lanAddresses(scheme, ln.Addr().String()) {
		fmt.Printf("  also: %s\n", a)
	}
	if seq == 0 {
		fmt.Printf("  the location is empty: create the competition in the organizer application, or restore a\n  backup there at first start or with: tpz restore <file.zip> %s\n", *location)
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
	// The public feed on its own listener, so that it can be firewalled
	// apart from the judging applications (25.6). It stays plain HTTP: a
	// relay cannot verify a self-signed certificate it has never seen.
	var feedSrv *http.Server
	if *feedListen != "" && *feedListen != "off" {
		fln, err := net.Listen("tcp", *feedListen)
		if err != nil {
			return fail(fmt.Errorf("feed listener: %w", err))
		}
		feedSrv = &http.Server{Handler: g.FeedHandler(), ReadHeaderTimeout: 10 * time.Second}
		fmt.Printf("  public feed (relays): %s/feed\n", serveAddress("http", fln.Addr().String()))
		go feedSrv.Serve(fln)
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

// probeURL is where the program asks, on this machine, whether a server
// answers on the address it listened on.
func probeURL(scheme, addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	if host == "" || host == "::" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/api/address"
}

// qrText renders the address as a scannable code for the terminal (1.3).
func qrText(address string) string {
	q, err := qrcode.New(address, qrcode.Medium)
	if err != nil {
		return ""
	}
	return q.ToSmallString(false)
}

// withoutDefaultPort drops the port from an address when it is the one the
// scheme implies, as a browser does: http://192.168.1.20:80 is shown, typed
// and held as a device's server address as http://192.168.1.20.
func withoutDefaultPort(address string) string {
	if strings.HasPrefix(address, "https://") {
		return strings.TrimSuffix(address, ":443")
	}
	return strings.TrimSuffix(address, ":80")
}

// serveAddress renders the listen address as the URL clients open.
func serveAddress(scheme, addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return scheme + "://" + addr
	}
	if host == "" || host == "::" || host == "0.0.0.0" {
		host = "localhost"
		if ips := lanIPs(); len(ips) > 0 {
			host = ips[0]
		}
	}
	return withoutDefaultPort(fmt.Sprintf("%s://%s:%s", scheme, host, port))
}

// lanAddresses lists the machine's other addresses: the ones after the
// first, which serveAddress shows.
func lanAddresses(scheme, addr string) []string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil
	}
	return otherAddresses(scheme, port, lanIPs())
}

// otherAddresses renders every address after the first. A machine that is
// on no network has none at all, and the program still serves on it (1.4):
// the venue's network may only come up later.
func otherAddresses(scheme, port string, ips []string) []string {
	var out []string
	for i, ip := range ips {
		if i == 0 {
			continue
		}
		out = append(out, withoutDefaultPort(fmt.Sprintf("%s://%s:%s", scheme, ip, port)))
	}
	return out
}

// lanIPs lists the machine's IPv4 addresses, private ones first.
func lanIPs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var private, other []string
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok || ipnet.IP.To4() == nil || ipnet.IP.IsLoopback() || ipnet.IP.IsLinkLocalUnicast() {
			continue
		}
		if ipnet.IP.IsPrivate() {
			private = append(private, ipnet.IP.String())
		} else {
			other = append(other, ipnet.IP.String())
		}
	}
	return append(private, other...)
}
