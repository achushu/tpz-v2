package store

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// The competition log file (design §8.6, stack.md S3) is a zip archive of the
// store: a manifest, the database taken as a consistent online copy, and the
// devices folder. It is the export of a whole competition and the backup
// format (2.12, 17.5). Restore recreates the log entries exactly as exported
// and refuses a location that already holds data, a newer format, or a
// snapshot that does not match its log.

// ManifestFormat identifies the archive in its manifest.
const ManifestFormat = "tpz-competition-log"

// ManifestFile is the manifest's name inside the archive.
const ManifestFile = "manifest.json"

// Manifest describes a competition log file.
type Manifest struct {
	Format        string    `json:"format"`
	StoreVersion  int       `json:"store_version"`
	Competition   string    `json:"competition,omitempty"`
	ServerAddress string    `json:"server_address,omitempty"`
	Program       string    `json:"program,omitempty"`
	ExportedAt    time.Time `json:"exported_at"`
	// LastSeq is the sequence number of the last log entry in the file.
	LastSeq int64 `json:"last_seq"`
	// DatabaseSHA256 and DatabaseSize let a restore detect a damaged or
	// edited database before it is examined further.
	DatabaseSHA256 string `json:"database_sha256"`
	DatabaseSize   int64  `json:"database_size"`
}

// ExportInfo is what the manifest records about the exporting server. The
// store knows none of it itself.
type ExportInfo struct {
	Competition   string
	ServerAddress string
	Program       string
}

// Export writes a competition log file. The database is copied with VACUUM
// INTO, a consistent snapshot that does not pause writers (17.5).
func (s *Store) Export(ctx context.Context, w io.Writer, info ExportInfo) (*Manifest, error) {
	tmp := filepath.Join(s.location, fmt.Sprintf(".export-%d.sqlite", time.Now().UnixNano()))
	defer os.Remove(tmp)
	// VACUUM INTO refuses to run inside a transaction and wants the target
	// absent; it reads one consistent snapshot of the database and the WAL.
	s.exchange.RLock()
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", filepath.ToSlash(tmp))
	s.exchange.RUnlock()
	if err != nil {
		return nil, fmt.Errorf("copying the store: %w", err)
	}
	lastSeq, err := lastSeqOf(ctx, tmp)
	if err != nil {
		return nil, err
	}
	sum, size, err := fileDigest(tmp)
	if err != nil {
		return nil, err
	}
	m := &Manifest{
		Format: ManifestFormat, StoreVersion: FormatVersion,
		Competition: info.Competition, ServerAddress: info.ServerAddress, Program: info.Program,
		ExportedAt: time.Now().UTC().Round(time.Second), LastSeq: lastSeq,
		DatabaseSHA256: sum, DatabaseSize: size,
	}

	zw := zip.NewWriter(w)
	if err := writeManifest(zw, m); err != nil {
		return nil, err
	}
	if err := addFile(zw, DatabaseFile, tmp); err != nil {
		return nil, err
	}
	devices := filepath.Join(s.location, DevicesFolder)
	err = filepath.WalkDir(devices, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(devices, p)
		if err != nil {
			return err
		}
		return addFile(zw, path.Join(DevicesFolder, filepath.ToSlash(rel)), p)
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("adding the devices folder: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return m, nil
}

// ExportFile writes a competition log file to a path, replacing nothing until
// the whole file has been written.
func (s *Store) ExportFile(ctx context.Context, name string, info ExportInfo) (*Manifest, error) {
	tmp := name + ".partial"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	m, err := s.Export(ctx, f, info)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, name)
	}
	if err != nil {
		os.Remove(tmp)
		return nil, err
	}
	return m, nil
}

func lastSeqOf(ctx context.Context, dbPath string) (int64, error) {
	db, err := openDB(dbPath, true)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var seq int64
	err = db.QueryRowContext(ctx, "SELECT coalesce(max(seq), 0) FROM log").Scan(&seq)
	return seq, err
}

func fileDigest(name string) (sum string, size int64, err error) {
	f, err := os.Open(name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	size, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), size, err
}

func writeManifest(zw *zip.Writer, m *Manifest) error {
	w, err := zw.CreateHeader(&zip.FileHeader{Name: ManifestFile, Method: zip.Deflate, Modified: m.ExportedAt})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(m)
}

func addFile(zw *zip.Writer, name, src string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: st.ModTime()})
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

// ReadManifest reads the manifest of a competition log file without
// restoring it, for the start-up address warning (1.3) and for listing
// backups.
func ReadManifest(name string) (*Manifest, error) {
	zr, err := zip.OpenReader(name)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return readManifest(&zr.Reader)
}

func readManifest(zr *zip.Reader) (*Manifest, error) {
	for _, f := range zr.File {
		if f.Name != ManifestFile {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		var m Manifest
		if err := json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&m); err != nil {
			return nil, fmt.Errorf("reading %s: %w", ManifestFile, err)
		}
		if m.Format != ManifestFormat {
			return nil, fmt.Errorf("the file is not a competition log file (format %q)", m.Format)
		}
		return &m, nil
	}
	return nil, errors.New("the file is not a competition log file: it has no manifest")
}

// Restore recreates a competition from a log file into an empty location
// (2.12). Nothing passes through import or commands: the database is placed
// as exported, so every log entry keeps its sequence, time, actor and
// device. Before the location is accepted the database is checked against
// the manifest, its integrity is checked, an older format is upgraded, and
// the state is rebuilt from the log and compared with the snapshot; any
// failure removes what was written and reports the reason. The archive is
// never modified.
func Restore(ctx context.Context, archive, location string, model Model) (*Manifest, error) {
	empty, contents, err := IsEmptyLocation(location)
	if err != nil {
		return nil, err
	}
	if !empty {
		return nil, fmt.Errorf("%w: %s holds %s", ErrNotEmpty, location, summarise(contents))
	}
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	m, err := readManifest(&zr.Reader)
	if err != nil {
		return nil, err
	}
	if m.StoreVersion > FormatVersion {
		return nil, fmt.Errorf("%w (the file is store format %d; this program reads up to %d)", ErrNewerFormat, m.StoreVersion, FormatVersion)
	}

	created := false
	if _, err := os.Stat(location); errors.Is(err, os.ErrNotExist) {
		created = true
	}
	undo := func() {
		if created {
			os.RemoveAll(location)
			return
		}
		os.Remove(filepath.Join(location, DatabaseFile))
		os.Remove(filepath.Join(location, DatabaseFile+"-wal"))
		os.Remove(filepath.Join(location, DatabaseFile+"-shm"))
		os.RemoveAll(filepath.Join(location, DevicesFolder))
	}
	if err := os.MkdirAll(filepath.Join(location, DevicesFolder), 0o755); err != nil {
		return nil, err
	}
	if err := extract(&zr.Reader, location, m); err != nil {
		undo()
		return nil, err
	}
	if err := checkRestored(ctx, filepath.Join(location, DatabaseFile), model); err != nil {
		undo()
		return nil, err
	}
	return m, nil
}

func summarise(names []string) string {
	if len(names) <= 5 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:5], ", "), len(names)-5)
}

func extract(zr *zip.Reader, location string, m *Manifest) error {
	sawDB := false
	for _, f := range zr.File {
		switch {
		case f.Name == ManifestFile:
			continue
		case f.Name == DatabaseFile:
			sawDB = true
		case strings.HasPrefix(f.Name, DevicesFolder+"/"):
			if f.FileInfo().IsDir() {
				continue
			}
		default:
			return fmt.Errorf("the file holds an unexpected member %q", f.Name)
		}
		clean := path.Clean(f.Name)
		if clean != f.Name || strings.Contains(clean, "..") || path.IsAbs(clean) {
			return fmt.Errorf("the file holds an unsafe member name %q", f.Name)
		}
		dst := filepath.Join(location, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		sum, size, err := extractFile(f, dst)
		if err != nil {
			return err
		}
		if f.Name == DatabaseFile && (sum != m.DatabaseSHA256 || size != m.DatabaseSize) {
			return errors.New("the database in the file does not match its manifest: the file is damaged or was changed")
		}
	}
	if !sawDB {
		return fmt.Errorf("the file holds no %s", DatabaseFile)
	}
	return nil
}

func extractFile(f *zip.File, dst string) (sum string, size int64, err error) {
	rc, err := f.Open()
	if err != nil {
		return "", 0, err
	}
	defer rc.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(out, h), rc)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return hex.EncodeToString(h.Sum(nil)), size, err
}

// checkRestored opens the extracted database the way Open would, checks its
// integrity and verifies the snapshot against its log.
func checkRestored(ctx context.Context, dbPath string, model Model) error {
	db, err := openDB(dbPath, false)
	if err != nil {
		return err
	}
	defer db.Close()
	version, err := formatVersion(ctx, db)
	if err != nil {
		return err
	}
	switch {
	case version == 0:
		return errors.New("the database in the file holds no store")
	case version > FormatVersion:
		return fmt.Errorf("%w (format %d)", ErrNewerFormat, version)
	}
	var check string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return fmt.Errorf("the database in the file is damaged: %s", check)
	}
	if version < FormatVersion {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := upgrade(tx, version); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	// Triggers and model tables are created on the next Open; verification
	// needs only the log and the state as they are.
	return verify(ctx, db, model)
}

// Replace swaps this store's database for the one in a competition log
// file, in place and without restarting the program: the first-start
// restore the organizer application offers (17.6, 2.12). It is allowed only
// while the store holds no log entries, so that a competition can never be
// overwritten. The file is restored into a staging folder with every check
// Restore makes; only then is the empty database moved aside and the
// restored one put in its place and opened. When that fails the empty one is
// put back, and the store goes on as it was. The staging folder's devices
// folder is returned for the health monitor to adopt, since the store does
// not own it (section 2.6); the caller removes the staging folder.
func (s *Store) Replace(ctx context.Context, archive string) (m *Manifest, staging string, err error) {
	notEmpty := func(seq int64) error {
		return fmt.Errorf("%w: the competition here has %d log entries", ErrNotEmpty, seq)
	}
	if seq, err := s.LastSeq(ctx); err != nil {
		return nil, "", err
	} else if seq > 0 {
		return nil, "", notEmpty(seq)
	}
	staging = filepath.Join(s.location, ".restore")
	os.RemoveAll(staging)
	defer func() {
		if err != nil {
			os.RemoveAll(staging)
			m, staging = nil, ""
		}
	}()
	if m, err = Restore(ctx, archive, staging, s.model); err != nil {
		return m, staging, err
	}

	// From here nothing else uses the store: what was in progress has ended,
	// and what comes waits. A command may have been accepted while the file
	// was checked, and an accepted command is never given up (17.1).
	s.exchange.Lock()
	defer s.exchange.Unlock()
	seq, err := s.lastSeq(ctx)
	if err != nil {
		return m, staging, err
	}
	if seq > 0 {
		return m, staging, notEmpty(seq)
	}
	if err := s.exchangeDatabase(ctx, staging); err != nil {
		return m, staging, fmt.Errorf("putting the restored competition in place: %w", err)
	}
	return m, staging, nil
}

// exchangeDatabase puts the database in the folder from in the place of the
// store's, which is closed, and opens it. On an error the store's own is back
// in its place and open again, unless the error says otherwise. The caller
// holds the exchange lock for writing.
func (s *Store) exchangeDatabase(ctx context.Context, from string) (err error) {
	aside := filepath.Join(s.location, ".replaced")
	os.RemoveAll(aside)
	if err := os.MkdirAll(aside, 0o755); err != nil {
		return err
	}
	var moved []string // the store's own files, by their place in the location
	placing := false   // whether what lies in the location may be the restored database's
	defer func() {
		if err == nil {
			os.RemoveAll(aside)
			return
		}
		if uerr := s.undoExchange(aside, moved, placing); uerr != nil {
			err = fmt.Errorf("%w; the empty database, in %s, could not be put back: %w", err, aside, uerr)
		}
	}()

	if err := s.db.Close(); err != nil {
		return err
	}
	for _, p := range DatabaseFiles(s.location) {
		if err := insist(func() error { return os.Rename(p, filepath.Join(aside, filepath.Base(p))) }); err != nil {
			return err
		}
		moved = append(moved, p)
	}
	placing = true
	for _, p := range DatabaseFiles(from) {
		if err := insist(func() error { return os.Rename(p, filepath.Join(s.location, filepath.Base(p))) }); err != nil {
			return err
		}
	}
	db, err := openDB(filepath.Join(s.location, DatabaseFile), false)
	if err != nil {
		return err
	}
	s.db = db
	return s.initialise(ctx)
}

// undoExchange puts the store's own database back and opens it again. What is
// there of the restored one goes first, its journal too, which the store's
// own must not be opened with.
func (s *Store) undoExchange(aside string, moved []string, placing bool) error {
	s.db.Close()
	if placing {
		for _, p := range DatabaseFiles(s.location) {
			if err := insist(func() error { return os.Remove(p) }); err != nil {
				return err
			}
		}
	}
	for _, p := range moved {
		if err := insist(func() error { return os.Rename(filepath.Join(aside, filepath.Base(p)), p) }); err != nil {
			return err
		}
	}
	db, err := openDB(filepath.Join(s.location, DatabaseFile), false)
	if err != nil {
		return err
	}
	s.db = db
	os.RemoveAll(aside)
	return nil
}

// insist moves or removes a file, and tries for a second while it is refused:
// on Windows a virus scanner opens a file that was just written, and a file
// that is open cannot be moved.
func insist(do func() error) (err error) {
	for range 20 {
		if err = do(); err == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return err
}
