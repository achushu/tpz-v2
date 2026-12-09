package gateway

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
	"tpz/internal/update"
)

// Updating the program from the organizer application (1.8–1.10, 21.7,
// design §14). The organizer chooses an update package; the server keeps
// it, verifies it in full and answers with what it would change; on
// confirmation the program stops serving, applies it and starts the new
// version, and every client reconnects as after any restart (17.3).
//
// The gateway only receives, verifies and previews: replacing the program
// is the program's, through OnUpdate. The two endpoints that take a package
// or start the update answer only requests from the server machine itself
// (21.7): the connection to other devices may be unencrypted (21.5), and a
// session overheard on the venue network must not be enough to replace the
// program that runs the competition.

// maxUpdatePackage bounds an uploaded update package. One is a few
// megabytes; an older full install package, with a toolchain in it and
// refused anyway, is far larger.
const maxUpdatePackage = 256 << 20

func (g *Server) updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/update", g.auth(g.serveUpdateStatus))
	mux.HandleFunc("POST /api/update/package", g.auth(g.serveUpdatePackage))
	mux.HandleFunc("POST /api/update/apply", g.auth(g.serveUpdateApply))
}

// updatePreview is what a staged package would do to this installation.
type updatePreview struct {
	// Digest is the SHA-256 of the uploaded zip; the confirmation names it,
	// so that what is applied is what was shown.
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
	*update.Plan
	// StoreFormat is the store format the package's program writes, 0 when
	// the package does not say; CurrentFormat is the competition's now.
	StoreFormat   int `json:"store_format"`
	CurrentFormat int `json:"current_format"`
	// Converts is set when the new version will convert the competition to
	// a newer store format on its first start, after which the previous
	// version cannot open it; a copy of the database is kept (1.10).
	Converts bool `json:"converts"`
	// Refused says why the package cannot be applied, when it cannot.
	Refused string `json:"refused,omitempty"`
	// Judging names the rings with a routine being judged (1.9).
	Judging []string `json:"judging"`
}

type updateStatus struct {
	// Available is false when this program does not run from an
	// installation, and Local when the request does not come from the
	// server machine; the page says which.
	Available bool           `json:"available"`
	Local     bool           `json:"local"`
	Version   string         `json:"version"`
	Last      *update.Status `json:"last,omitempty"`
	// Previous is the version kept from before the last update.
	Previous string `json:"previous,omitempty"`
}

func (g *Server) canUpdate() bool { return g.Install != "" && g.OnUpdate != nil }

func (g *Server) serveUpdateStatus(w http.ResponseWriter, r *http.Request) {
	st := updateStatus{Available: g.canUpdate(), Local: fromThisMachine(r), Version: g.Version}
	if st.Available {
		st.Last, _ = update.ReadStatus(g.Install)
		if j, _ := update.Previous(g.Install); j != nil {
			st.Previous = j.From
		}
	}
	writeJSON(w, http.StatusOK, st)
}

// updateAllowed answers the refusals common to both changing endpoints.
func (g *Server) updateAllowed(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case !g.canUpdate():
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this program does not run from an install package, so it cannot be updated from here"})
	case !fromThisMachine(r):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the program is updated from the server machine's own browser only"})
	case g.isUpdating():
		writeJSON(w, http.StatusConflict, map[string]string{"error": "an update is already being applied"})
	default:
		return true
	}
	return false
}

func (g *Server) isUpdating() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.updating
}

// serveUpdatePackage takes an update package (the body is the zip), keeps
// it in the installation's state folder and answers with its preview. A
// package that fails any check is discarded with the reason.
func (g *Server) serveUpdatePackage(w http.ResponseWriter, r *http.Request) {
	if !g.updateAllowed(w, r) {
		return
	}
	staged := update.Staged(g.Install)
	if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot write into the installation: " + err.Error()})
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(staged), "upload-*.zip")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot write into the installation: " + err.Error()})
		return
	}
	_, err = io.Copy(tmp, http.MaxBytesReader(w, r.Body, maxUpdatePackage))
	tmp.Close()
	if err != nil {
		os.Remove(tmp.Name())
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "the file is too large to be an update package"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the upload did not complete"})
		return
	}
	os.Remove(staged)
	if err := os.Rename(tmp.Name(), staged); err != nil {
		os.Remove(tmp.Name())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot keep the package: " + err.Error()})
		return
	}
	preview, err := g.previewUpdate(r, staged)
	if err != nil {
		os.Remove(staged)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

// previewUpdate verifies the staged package and compares it with the
// installation and the competition.
func (g *Server) previewUpdate(r *http.Request, staged string) (*updatePreview, error) {
	p, err := update.Open(staged)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	plan, err := p.Plan(g.Install)
	if err != nil {
		return nil, err
	}
	// This program opened the competition, so the store is in its format.
	pv := &updatePreview{Digest: p.Digest, Size: p.Size, Plan: plan, StoreFormat: p.StoreFormat, CurrentFormat: store.FormatVersion, Judging: []string{}}
	switch {
	case p.StoreFormat != 0 && p.StoreFormat < store.FormatVersion:
		pv.Refused = fmt.Sprintf("version %s cannot open this competition: it reads store format %d and the competition is stored in format %d", p.Version, p.StoreFormat, store.FormatVersion)
	case !plan.Changes():
		pv.Refused = "the installation already has every file of this package"
	}
	pv.Converts = p.StoreFormat > store.FormatVersion
	err = g.store.Read(r.Context(), func(tx *sql.Tx) error {
		judging, err := domain.RingsJudging(tx)
		if judging != nil {
			pv.Judging = judging
		}
		return err
	})
	if err != nil {
		return nil, errors.New("cannot read the competition")
	}
	return pv, nil
}

// serveUpdateApply starts the update the organizer confirmed. The request
// names the digest of the package it was shown; a routine being judged in
// any ring needs a second, explicit confirmation (1.9). The answer is sent
// before the program stops serving.
func (g *Server) serveUpdateApply(w http.ResponseWriter, r *http.Request) {
	if !g.updateAllowed(w, r) {
		return
	}
	var req struct {
		Digest         string `json:"digest"`
		ConfirmJudging bool   `json:"confirm_judging"`
	}
	if !readBody(w, r, &req) {
		return
	}
	staged := update.Staged(g.Install)
	if _, err := os.Stat(staged); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no update package is waiting: choose the package again"})
		return
	}
	pv, err := g.previewUpdate(r, staged)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	switch {
	case req.Digest == "" || req.Digest != pv.Digest:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "the package waiting is not the one shown: choose the package again"})
		return
	case pv.Refused != "":
		writeJSON(w, http.StatusConflict, map[string]string{"error": pv.Refused})
		return
	case len(pv.Judging) > 0 && !req.ConfirmJudging:
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a routine is being judged", "code": "judging", "judging": pv.Judging})
		return
	}
	g.mu.Lock()
	already := g.updating
	g.updating = true
	g.mu.Unlock()
	if already {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "an update is already being applied"})
		return
	}
	user, _ := r.Context().Value(userKey{}).(string)
	g.Logf("update: %s applies %s over %s", user, pv.To, pv.From)
	writeJSON(w, http.StatusOK, map[string]any{"restarting": true, "from": pv.From, "to": pv.To, "at": time.Now().UTC()})
	g.OnUpdate(staged)
}

// fromThisMachine reports whether a request was made on the server machine
// itself: from a loopback address, or from one of the machine's own
// addresses, which is what its browser uses when it opens the address the
// devices are given.
func fromThisMachine(r *http.Request) bool {
	addrs, _ := net.InterfaceAddrs()
	return localRemote(r.RemoteAddr, addrs)
}

func localRemote(remote string, own []net.Addr) bool {
	ap, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	ip := ap.Addr().Unmap().WithZone("")
	if ip.IsLoopback() {
		return true
	}
	for _, a := range own {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if o, ok := netip.AddrFromSlice(ipnet.IP); ok && o.Unmap() == ip {
			return true
		}
	}
	return false
}

// remoteHost is the host part of a request's remote address.
func remoteHost(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return remote
	}
	return host
}
