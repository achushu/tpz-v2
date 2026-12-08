package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"tpz/internal/auth"
	"tpz/internal/backup"
	"tpz/internal/domain"
	"tpz/internal/store"
)

// Backups (17.5, 17.6): the schedule follows the competition's settings,
// the organizer takes one on demand, and a competition log file can be
// restored in place at first start, before any credential or log entry
// exists, which is how a replacement machine takes over (design §8.6).

// configureBackups applies the backup settings to the service.
func (g *Server) configureBackups(tx *sql.Tx) {
	if g.Backups == nil {
		return
	}
	g.Backups.Info = g.exportInfo
	comp, err := domain.GetCompetition(tx)
	if err != nil || comp == nil {
		return
	}
	g.Backups.Configure(backup.ConfigOf(comp.Settings))
}

// exportInfo is what a backup's manifest records about this server.
func (g *Server) exportInfo() store.ExportInfo {
	info := store.ExportInfo{ServerAddress: g.Address, Program: "tpz " + g.Version}
	g.store.Read(context.Background(), func(tx *sql.Tx) error {
		if c, _ := domain.GetCompetition(tx); c != nil {
			info.Competition = c.Name
		}
		return nil
	})
	return info
}

func (g *Server) serveBackupStatus(w http.ResponseWriter, r *http.Request) {
	if g.Backups == nil {
		writeJSON(w, http.StatusOK, backup.Status{})
		return
	}
	writeJSON(w, http.StatusOK, g.Backups.Status())
}

// serveBackupNow takes a backup on demand (17.5). A body naming a folder
// writes there instead of the configured location.
func (g *Server) serveBackupNow(w http.ResponseWriter, r *http.Request) {
	if g.Backups == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "backups are not available in this server"})
		return
	}
	var req struct {
		Location string `json:"location"`
	}
	if r.ContentLength > 0 && !readBody(w, r, &req) {
		return
	}
	g.store.Read(r.Context(), func(tx *sql.Tx) error { g.configureBackups(tx); return nil })
	var rec *backup.Record
	var err error
	if req.Location != "" {
		rec, err = g.Backups.NowTo(r.Context(), req.Location)
	} else {
		rec, err = g.Backups.Now(r.Context())
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// serveRestore restores a competition log file into this server's
// location at first start (17.6, 2.12). The body is the file. It is refused
// once an organizer account exists or the log holds entries, so that it can
// never overwrite a competition; the state is rebuilt from the file's log
// and checked against its snapshot before anything is replaced.
func (g *Server) serveRestore(w http.ResponseWriter, r *http.Request) {
	var first bool
	var seq int64
	g.store.Read(r.Context(), func(tx *sql.Tx) error {
		first, _ = auth.FirstStart(tx)
		return nil
	})
	seq, _ = g.store.LastSeq(r.Context())
	if !first || seq > 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this location already holds a competition; restore into an empty location"})
		return
	}
	tmp, err := os.CreateTemp(g.store.Location(), ".upload-*.zip")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot write the upload"})
		return
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, http.MaxBytesReader(w, r.Body, 4<<30))
	tmp.Close()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the upload did not complete"})
		return
	}
	m, staging, err := g.store.Replace(r.Context(), tmp.Name())
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, store.ErrNotEmpty) {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	defer os.RemoveAll(staging)
	if g.monitor != nil {
		if err := g.monitor.Replace(filepath.Join(staging, store.DevicesFolder)); err != nil {
			g.Logf("restore: health history not adopted: %v", err)
		}
	}
	g.mu.Lock()
	g.fetches = nil
	g.mu.Unlock()
	if g.OnRestore != nil {
		g.OnRestore()
	}
	g.refreshAll()
	g.Logf("restored %q (%d log entries, exported %s)", m.Competition, m.LastSeq, m.ExportedAt.Format(time.RFC3339))
	writeJSON(w, http.StatusOK, map[string]any{"competition": m.Competition, "last_seq": m.LastSeq, "exported_at": m.ExportedAt, "message": fmt.Sprintf("restored %q with %d log entries; sign in with the competition's organizer account", m.Competition, m.LastSeq)})
}
