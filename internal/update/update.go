// Package update applies an update package to an installation (task 54;
// 1.8–1.10, design §14): the folder the packager wrote, or its zip, with a
// manifest listing every file and its SHA-256.
//
// An update never trusts the package further than its manifest. Every file
// is checked against its checksum before anything in the installation
// changes; only files the manifest lists are written, and only files the
// installation's previous manifest listed, unchanged since, are removed.
// Whatever is replaced or removed is first moved into the installation's
// state folder with a journal, so that Rollback puts the installation back
// exactly as it was, and an update that fails part-way undoes itself.
//
// The package knows nothing of the server or the store. The program adds
// what concerns a competition (the store format, the copy of the database)
// around it.
package update

import (
	"archive/zip"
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
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	// ProductName is the name every package's manifest carries.
	ProductName = "Ten Point Zero"
	// ManifestFile is the manifest, at the root of a package and of an
	// installation.
	ManifestFile = "manifest.json"
	// StateFolder is the folder inside an installation that holds what
	// updating keeps: the previous version, the outcome of the last update,
	// a package waiting to be applied.
	StateFolder = ".update"

	previousFolder = "previous"
	incomingFolder = "incoming"
	trashFolder    = "trash"
	journalFile    = "journal.json"
	statusFile     = "status.json"
	stagedFile     = "staged.zip"
	databaseFolder = "database"
)

// ErrNotInstallation is returned for a folder that is not an installation.
var ErrNotInstallation = errors.New("not a Ten Point Zero installation")

// ErrNoPrevious is returned by Rollback when no previous version is kept.
var ErrNoPrevious = errors.New("no previous version is kept in this installation")

// Manifest is a package's manifest as updating reads it. The packager
// (tools/package) writes it.
type Manifest struct {
	Name    string    `json:"name"`
	Version string    `json:"version"`
	OS      string    `json:"os"`
	Arch    string    `json:"arch"`
	Built   time.Time `json:"built"`
	// Toolchain and Node are set only in a full install package of the kind
	// built before there was one package (task 55): it carried a Go
	// toolchain and Node, and is not accepted as an update.
	Toolchain bool `json:"toolchain"`
	Node      bool `json:"node"`
	// StoreFormat is the store format the package's program writes; 0 in a
	// package built before the manifest carried it.
	StoreFormat int `json:"store_format,omitempty"`
	// Files maps each file's slash-separated path to its SHA-256. An older
	// full install package lists its toolchain trees without checksums.
	Files map[string]string `json:"files"`
}

// Program is the name of the program file in a package for the manifest's
// operating system.
func (m *Manifest) Program() string { return ProgramName(m.OS) }

// ProgramName is the program file's name on an operating system.
func ProgramName(goos string) string {
	if goos == "windows" {
		return "tpz.exe"
	}
	return "tpz"
}

// Installed reads the manifest of an installation. A folder without a
// manifest of this product, or without the program beside it, is not an
// installation: a program built in a source checkout is not one.
func Installed(dir string) (*Manifest, error) {
	b, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w (no %s)", dir, ErrNotInstallation, ManifestFile)
		}
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil || m.Name != ProductName {
		return nil, fmt.Errorf("%s: %w (%s is not this program's)", dir, ErrNotInstallation, ManifestFile)
	}
	if _, err := os.Stat(filepath.Join(dir, ProgramName(runtime.GOOS))); err != nil {
		return nil, fmt.Errorf("%s: %w (no %s)", dir, ErrNotInstallation, ProgramName(runtime.GOOS))
	}
	return &m, nil
}

// InstallOf returns the installation a program file belongs to: its folder,
// when that is an installation, and "" otherwise.
func InstallOf(exe string) string {
	dir := filepath.Dir(exe)
	if filepath.Base(exe) != ProgramName(runtime.GOOS) {
		return ""
	}
	if _, err := Installed(dir); err != nil {
		return ""
	}
	return dir
}

// Package is an opened update package whose every file has been checked
// against the manifest.
type Package struct {
	Manifest
	// Source is the zip file or folder the package was opened from.
	Source string
	// Digest is the SHA-256 of the zip file; "" for a folder.
	Digest string
	// Size is the total size of the package's files.
	Size int64

	fsys     fs.FS
	manifest []byte
	closer   io.Closer
}

// Open opens an update package, a folder or a zip of one, and verifies it:
// the manifest is this product's, for this machine, and of an update
// package, every listed path stays inside the installation, and every listed
// file is present with the checksum the manifest gives.
func Open(source string) (*Package, error) {
	fi, err := os.Stat(source)
	if err != nil {
		return nil, err
	}
	p := &Package{Source: source}
	if fi.IsDir() {
		p.fsys = os.DirFS(source)
	} else {
		zr, err := zip.OpenReader(source)
		if err != nil {
			return nil, fmt.Errorf("not a zip file: %w", err)
		}
		p.closer = zr
		root, err := zipRoot(&zr.Reader)
		if err != nil {
			zr.Close()
			return nil, err
		}
		p.fsys = &zr.Reader
		if root != "." {
			if p.fsys, err = fs.Sub(&zr.Reader, root); err != nil {
				zr.Close()
				return nil, err
			}
		}
		if p.Digest, err = digestFile(source); err != nil {
			zr.Close()
			return nil, err
		}
	}
	if err := p.verify(); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// Close releases the package's file.
func (p *Package) Close() error {
	if p.closer == nil {
		return nil
	}
	c := p.closer
	p.closer = nil
	return c.Close()
}

// zipRoot finds the folder inside a zip that holds the manifest: the root,
// or the one top-level folder the packager's zip has.
func zipRoot(zr *zip.Reader) (string, error) {
	root := ""
	for _, f := range zr.File {
		dir, name := path.Split(f.Name)
		if name != ManifestFile || strings.Count(dir, "/") > 1 {
			continue
		}
		if root != "" {
			return "", errors.New("the zip holds more than one package")
		}
		root = strings.TrimSuffix(dir, "/")
		if root == "" {
			root = "."
		}
	}
	if root == "" {
		return "", fmt.Errorf("the zip holds no %s: it is not an update package", ManifestFile)
	}
	return root, nil
}

func (p *Package) verify() error {
	b, err := fs.ReadFile(p.fsys, ManifestFile)
	if err != nil {
		return fmt.Errorf("no %s: it is not an update package", ManifestFile)
	}
	if err := json.Unmarshal(b, &p.Manifest); err != nil {
		return fmt.Errorf("%s cannot be read: %v", ManifestFile, err)
	}
	p.manifest = b
	if p.Name != ProductName {
		return fmt.Errorf("the package is not a %s package", ProductName)
	}
	if p.OS != runtime.GOOS || p.Arch != runtime.GOARCH {
		return fmt.Errorf("the package is for %s/%s and this machine is %s/%s", p.OS, p.Arch, runtime.GOOS, runtime.GOARCH)
	}
	if p.Toolchain || p.Node {
		return errors.New("this is an older full install package, which carries a toolchain and cannot update an installation: unpack it to a folder of its own instead")
	}
	if _, ok := p.Files[p.Program()]; !ok {
		return fmt.Errorf("the package holds no %s", p.Program())
	}
	for _, rel := range sortedKeys(p.Files) {
		if err := checkPath(rel); err != nil {
			return err
		}
		sum := p.Files[rel]
		if len(sum) != sha256.Size*2 {
			return fmt.Errorf("%s is listed without a checksum", rel)
		}
		f, err := p.fsys.Open(rel)
		if err != nil {
			return fmt.Errorf("%s is listed in the manifest and missing from the package", rel)
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s cannot be read: %v", rel, err)
		}
		if hex.EncodeToString(h.Sum(nil)) != sum {
			return fmt.Errorf("%s does not match its checksum: the package is damaged or was changed", rel)
		}
		p.Size += n
	}
	return nil
}

// checkPath refuses a manifest path that could leave the installation or
// reach what updating keeps for itself.
func checkPath(rel string) error {
	if !fs.ValidPath(rel) || rel == "." || strings.ContainsAny(rel, `\:`) {
		return fmt.Errorf("the manifest lists %q, which is not a path inside the package", rel)
	}
	first, _, _ := strings.Cut(rel, "/")
	if strings.EqualFold(first, StateFolder) || strings.EqualFold(rel, ManifestFile) {
		return fmt.Errorf("the manifest lists %q, which a package may not carry", rel)
	}
	return nil
}

// Plan is what applying a package to an installation would change.
type Plan struct {
	From      string    `json:"from"`
	FromBuilt time.Time `json:"from_built"`
	To        string    `json:"to"`
	ToBuilt   time.Time `json:"to_built"`
	// Older is set when the package was built before the installed version.
	Older bool `json:"older"`
	// Added, Replaced and Removed are the files that change; Same counts
	// those the installation already has as the package has them.
	Added    []string `json:"added"`
	Replaced []string `json:"replaced"`
	Removed  []string `json:"removed"`
	Same     int      `json:"same"`
}

// Changes reports whether applying would change anything.
func (pl *Plan) Changes() bool { return len(pl.Added)+len(pl.Replaced)+len(pl.Removed) > 0 }

// Plan compares the package with an installation without changing it.
func (p *Package) Plan(install string) (*Plan, error) {
	old, err := Installed(install)
	if err != nil {
		return nil, err
	}
	pl := &Plan{From: old.Version, FromBuilt: old.Built, To: p.Version, ToBuilt: p.Built, Added: []string{}, Replaced: []string{}, Removed: []string{}}
	pl.Older = !p.Built.IsZero() && p.Built.Before(old.Built)
	for _, rel := range sortedKeys(p.Files) {
		sum, err := digestFile(filepath.Join(install, filepath.FromSlash(rel)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			pl.Added = append(pl.Added, rel)
		case err != nil:
			return nil, err
		case sum == p.Files[rel]:
			pl.Same++
		default:
			pl.Replaced = append(pl.Replaced, rel)
		}
	}
	// A file the installed version shipped and the new one does not is
	// removed, but only as it was shipped: anything changed since, and
	// anything listed without a checksum (the toolchain an installation
	// made from an older full package still has), stays.
	for _, rel := range sortedKeys(old.Files) {
		if _, kept := p.Files[rel]; kept || old.Files[rel] == "" || checkPath(rel) != nil {
			continue
		}
		if sum, err := digestFile(filepath.Join(install, filepath.FromSlash(rel))); err == nil && sum == old.Files[rel] {
			pl.Removed = append(pl.Removed, rel)
		}
	}
	return pl, nil
}

// Journal records one applied update: what Rollback needs to undo it. It is
// kept with the previous version's files in the installation's state folder.
type Journal struct {
	From     string    `json:"from"`
	To       string    `json:"to"`
	At       time.Time `json:"at"`
	Added    []string  `json:"added"`
	Replaced []string  `json:"replaced"`
	Removed  []string  `json:"removed"`
	// Database is what the program recorded about the competition's store
	// when it applied the update; nil when there was none.
	Database *Database `json:"database,omitempty"`
}

// Database describes a competition's store as it stood before an update,
// for the program's use when the update is rolled back.
type Database struct {
	// Location is the competition location, as an absolute path.
	Location string `json:"location"`
	// Format and LastSeq are the store format and the last log sequence
	// before the update.
	Format  int   `json:"format"`
	LastSeq int64 `json:"last_seq"`
	// Copied is set when a copy of the database files was kept, in
	// DatabaseCopy(installation).
	Copied bool `json:"copied"`
}

// Options steer Apply.
type Options struct {
	// Protect lists folders that must not be written into: the competition
	// location, when it lies inside the installation.
	Protect []string
	// Now stamps the journal; nil means the system clock.
	Now func() time.Time
}

// Apply brings an installation to the package's version. The new files are
// first written beside the installation's own, so that a package that cannot
// be read in full changes nothing; then each changed file is moved into the
// state folder and its replacement moved into place, the program last. An
// error in that second step is undone before Apply returns.
func (p *Package) Apply(install string, o Options) (*Journal, error) {
	pl, err := p.Plan(install)
	if err != nil {
		return nil, err
	}
	for _, rel := range concat(pl.Added, pl.Replaced, pl.Removed) {
		target := filepath.Join(install, filepath.FromSlash(rel))
		for _, dir := range o.Protect {
			if within(dir, target) {
				return nil, fmt.Errorf("the package would write %s inside %s, which holds a competition", rel, dir)
			}
		}
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	state := filepath.Join(install, StateFolder)
	stash := filepath.Join(state, previousFolder)
	incoming := filepath.Join(state, incomingFolder)
	os.RemoveAll(filepath.Join(state, trashFolder)) // what is still in use stays
	os.RemoveAll(incoming)
	if err := displaceTree(state, stash); err != nil {
		return nil, fmt.Errorf("clearing the version kept before: %w", err)
	}

	// Step one: every new file, checked again as it is written.
	defer os.RemoveAll(incoming)
	for _, rel := range concat(pl.Added, pl.Replaced) {
		if err := p.extract(rel, filepath.Join(incoming, filepath.FromSlash(rel))); err != nil {
			return nil, err
		}
	}
	if err := writeFile(filepath.Join(incoming, ManifestFile), p.manifest, 0o644); err != nil {
		return nil, err
	}

	// Step two: the journal first, so that a half-made change can be undone.
	j := &Journal{From: pl.From, To: pl.To, At: now().UTC().Round(time.Second), Added: pl.Added, Replaced: pl.Replaced, Removed: pl.Removed}
	if err := os.MkdirAll(stash, 0o755); err != nil {
		return nil, err
	}
	if err := SaveJournal(install, j); err != nil {
		return nil, err
	}
	swap := func() error {
		program := p.Program()
		last := func(list []string) []string { // the program last
			out := make([]string, 0, len(list))
			for _, rel := range list {
				if rel != program {
					out = append(out, rel)
				}
			}
			for _, rel := range list {
				if rel == program {
					out = append(out, rel)
				}
			}
			return out
		}
		for _, rel := range pl.Removed {
			if err := move(filepath.Join(install, filepath.FromSlash(rel)), filepath.Join(stash, filepath.FromSlash(rel))); err != nil {
				return err
			}
			pruneEmpty(install, filepath.Dir(filepath.Join(install, filepath.FromSlash(rel))))
		}
		for _, rel := range pl.Added {
			if err := move(filepath.Join(incoming, filepath.FromSlash(rel)), filepath.Join(install, filepath.FromSlash(rel))); err != nil {
				return err
			}
		}
		if err := move(filepath.Join(install, ManifestFile), filepath.Join(stash, ManifestFile)); err != nil {
			return err
		}
		if err := move(filepath.Join(incoming, ManifestFile), filepath.Join(install, ManifestFile)); err != nil {
			return err
		}
		for _, rel := range last(pl.Replaced) {
			target := filepath.Join(install, filepath.FromSlash(rel))
			if err := move(target, filepath.Join(stash, filepath.FromSlash(rel))); err != nil {
				return err
			}
			if err := move(filepath.Join(incoming, filepath.FromSlash(rel)), target); err != nil {
				return err
			}
		}
		return nil
	}
	if err := swap(); err != nil {
		if _, rerr := Rollback(install); rerr != nil {
			return nil, fmt.Errorf("%w; and the installation could not be put back: %v", err, rerr)
		}
		return nil, fmt.Errorf("%w; the installation is as it was", err)
	}
	return j, nil
}

// extract writes one of the package's files, checking it against the
// manifest as it is copied.
func (p *Package) extract(rel, dst string) error {
	in, err := p.fsys.Open(rel)
	if err != nil {
		return err
	}
	defer in.Close()
	mode := fs.FileMode(0o644)
	if fi, err := in.Stat(); err == nil && fi.Mode().Perm()&0o111 != 0 || rel == p.Program() {
		mode = 0o755
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		out.Close()
		return fmt.Errorf("writing %s: %w", rel, err)
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return fmt.Errorf("writing %s: %w", rel, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", rel, err)
	}
	if hex.EncodeToString(h.Sum(nil)) != p.Files[rel] {
		return fmt.Errorf("%s changed while it was read", rel)
	}
	return nil
}

// Previous returns the journal of the update whose previous version is
// kept, or nil when none is.
func Previous(install string) (*Journal, error) {
	b, err := os.ReadFile(filepath.Join(install, StateFolder, previousFolder, journalFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var j Journal
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, fmt.Errorf("the journal of the last update cannot be read: %v", err)
	}
	return &j, nil
}

// SaveJournal writes the journal beside the previous version's files.
func SaveJournal(install string, j *Journal) error {
	b, _ := json.MarshalIndent(j, "", "  ")
	return writeFile(filepath.Join(install, StateFolder, previousFolder, journalFile), b, 0o644)
}

// DatabaseCopy is the folder where the program keeps its copy of a
// competition's database from before an update.
func DatabaseCopy(install string) string {
	return filepath.Join(install, StateFolder, previousFolder, databaseFolder)
}

// Rollback undoes the last update: the files it added are removed and the
// files it replaced or removed are put back, the manifest with them. It
// tolerates an update that stopped part-way. The previous version is no
// longer kept afterwards.
func Rollback(install string) (*Journal, error) {
	j, err := Previous(install)
	if err != nil {
		return nil, err
	}
	if j == nil {
		return nil, ErrNoPrevious
	}
	state := filepath.Join(install, StateFolder)
	stash := filepath.Join(state, previousFolder)
	back := func(rel string) error {
		kept := filepath.Join(stash, filepath.FromSlash(rel))
		if _, err := os.Stat(kept); err != nil {
			return nil // never moved: the installation still has it
		}
		target := filepath.Join(install, filepath.FromSlash(rel))
		if err := displace(state, target); err != nil {
			return err
		}
		return move(kept, target)
	}
	// An added file had nothing in its place before the update, so whatever
	// is there now is the new version's.
	for _, rel := range j.Added {
		target := filepath.Join(install, filepath.FromSlash(rel))
		if err := displace(state, target); err != nil {
			return nil, err
		}
		pruneEmpty(install, filepath.Dir(target))
	}
	for _, rel := range concat(j.Replaced, j.Removed, []string{ManifestFile}) {
		if err := back(rel); err != nil {
			return nil, err
		}
	}
	os.RemoveAll(filepath.Join(state, incomingFolder))
	// The database copy, if any, is the caller's to use before this.
	if err := displaceTree(state, stash); err != nil {
		return nil, err
	}
	return j, nil
}

// Status is the outcome of the last update of an installation, kept for the
// organizer's page.
type Status struct {
	At   time.Time `json:"at"`
	From string    `json:"from"`
	To   string    `json:"to"`
	// Outcome is "updated", "rolled-back" (the new version did not start
	// and the previous one is back) or "failed" (nothing was changed, or the
	// installation needs attention; Detail says which).
	Outcome string `json:"outcome"`
	Detail  string `json:"detail,omitempty"`
	// PID is the process serving after a hand-over, when there is one.
	PID int `json:"pid,omitempty"`
}

// Outcomes of an update.
const (
	Updated    = "updated"
	RolledBack = "rolled-back"
	Failed     = "failed"
)

// ReadStatus returns the outcome of the last update, or nil.
func ReadStatus(install string) (*Status, error) {
	b, err := os.ReadFile(filepath.Join(install, StateFolder, statusFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s Status
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// WriteStatus records the outcome of an update.
func WriteStatus(install string, s Status) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return writeFile(filepath.Join(install, StateFolder, statusFile), b, 0o644)
}

// Staged is where an uploaded package waits to be applied.
func Staged(install string) string { return filepath.Join(install, StateFolder, stagedFile) }

// ---- files ----

func digestFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeFile(p string, b []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// move renames a file, creating the folder it goes to. A program that is
// running can be moved this way on every platform, which is what lets a
// server replace itself.
func move(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.Rename(from, to)
}

// displace gets a file out of the way: removed when that is possible, moved
// into the trash when it is in use (a running program on Windows cannot be
// deleted, only moved). The trash is emptied at the next update.
func displace(state, p string) error {
	err := os.Remove(p)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	trash := filepath.Join(state, trashFolder)
	if merr := os.MkdirAll(trash, 0o755); merr != nil {
		return err
	}
	for i := 0; i < 1000; i++ {
		dst := filepath.Join(trash, fmt.Sprintf("%d-%s", i, filepath.Base(p)))
		if _, serr := os.Lstat(dst); serr == nil {
			continue
		}
		if rerr := os.Rename(p, dst); rerr != nil {
			return fmt.Errorf("%s is in use and cannot be moved: %w", p, rerr)
		}
		return nil
	}
	return err
}

// displaceTree removes a folder, displacing the files in it that are in use.
func displaceTree(state, dir string) error {
	if err := os.RemoveAll(dir); err == nil {
		return nil
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return displace(state, p)
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.RemoveAll(dir)
}

// pruneEmpty removes dir and its parents while they are empty, up to and
// not including root.
func pruneEmpty(root, dir string) {
	for dir != root && within(root, dir) {
		// A folder only: os.Remove would as readily take a file of that name.
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || os.Remove(dir) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// within reports whether p is dir or lies inside it.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func concat(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}
