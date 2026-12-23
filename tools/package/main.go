// Command package assembles the package (tasks 53 and 55; 1.1, 1.4, 1.5, C1,
// stack.md S9): the built tpz binary with the client applications and
// rulesets embedded, the documentation and example files with a sample
// competition and a script that loads and serves it, the scripts that bring
// an existing installation to this version, and the source the program was
// built from, as one archive (task 74). There is one package: unpacked on a machine it is the
// installation, and given to an installation it is its update (1.8). It
// installs nothing system-wide, and it carries nothing to build with: a
// venue machine runs the program and does not build it.
//
// Every package gets a build number of its own, one more than the last, from
// the file BUILD beside this one, which is committed with the changes the
// package was built from. The version is the release and that number.
//
//	go run ./tools/package [-out <folder>] [-version <v>] [-zip]
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"tpz/internal/store"
)

// release is the program's release. A package's version is the release and
// its build number, v2.1.0-b102, unless -version names another. Two packages
// must never share a version: a device reloads after an update only when the
// version it runs is not the one the server serves (1.9, design §6.7).
const release = "v2.2.0"

// buildFile holds the number of the last package built. It goes up by one
// with every package and does not start again with a new release, so that the
// number alone names a package. A package given its version by -version takes
// no number.
const buildFile = "tools/package/BUILD"

// zipFolder is the one folder inside a package's zip. The zip's own name
// carries the version; the folder's does not, so that an installation's
// folder is called the same whichever version it was unpacked from, and the
// version it holds is what its manifest says.
const zipFolder = "tpz-v2"

// sourceZip is the source inside a package: one archive rather than a folder
// of some three hundred files that nobody at a venue opens. It holds the one
// folder src, so that unpacked where it lies it is beside docs and examples.
const sourceZip = "src.zip"

type options struct {
	root    string
	out     string
	version string
	zip     bool
	log     func(format string, args ...any)
}

func main() {
	var o options
	flag.StringVar(&o.out, "out", "", "the package folder (default dist/tpz-<version>-<os>-<arch>)")
	flag.StringVar(&o.version, "version", "", "the version stamped into the binary (default "+release+"-b<the next build number>)")
	flag.BoolVar(&o.zip, "zip", false, "also write <out>.zip")
	flag.Parse()
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	o.root = root
	o.log = func(format string, args ...any) { fmt.Printf(format+"\n", args...) }
	m, err := build(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("package %s: %d files, %d MB\n", m.Out, len(m.Files), m.Bytes>>20)
	if o.zip {
		fmt.Printf("    zip %s.zip\n", m.Out)
	}
	if m.Build != 0 {
		fmt.Printf("build %d: commit %s with the changes in this package\n", m.Build, buildFile)
	}
}

// repoRoot finds the repository: the folder holding go.mod.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

// manifest describes the package. StoreFormat is the store format the
// packaged program writes: updating an installation (internal/update) reads
// it to tell whether the program can open a competition and whether it will
// convert one (1.10). Build is the build number, absent when -version named
// the version. Commit is the commit checked out when the package was built and
// Modified says that the tree held changes beyond it; both are absent when the
// source is not a git checkout.
type manifest struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Build       int               `json:"build,omitempty"`
	Commit      string            `json:"commit,omitempty"`
	Modified    bool              `json:"modified,omitempty"`
	OS          string            `json:"os"`
	Arch        string            `json:"arch"`
	Built       time.Time         `json:"built"`
	Go          string            `json:"go"`
	StoreFormat int               `json:"store_format"`
	Out         string            `json:"-"`
	Bytes       int64             `json:"bytes"`
	Files       map[string]string `json:"files"` // path -> sha256
}

// licenceFiles are the program's licence and the notices for the third-party
// software inside it, at the root of the repository.
var licenceFiles = []string{"LICENSE", "THIRD-PARTY-NOTICES.txt"}

// nextBuild takes the next build number: it raises the number in buildFile
// and returns it. A build that then fails leaves a gap, and no number is
// given twice.
func nextBuild(root string) (int, error) {
	name := filepath.Join(root, filepath.FromSlash(buildFile))
	b, err := os.ReadFile(name)
	if err != nil {
		return 0, fmt.Errorf("the last build number: %w", err)
	}
	last, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || last < 0 {
		return 0, fmt.Errorf("%s must hold the last build number and nothing else (after a merge, keep the higher one)", buildFile)
	}
	if err := os.WriteFile(name, []byte(strconv.Itoa(last+1)+"\n"), 0o644); err != nil {
		return 0, fmt.Errorf("the build number: %w", err)
	}
	return last + 1, nil
}

// checkout returns the commit checked out at root and whether the tree holds
// changes beyond it, files not yet added included. The build number's own
// file does not count, since building a package changes it. The commit is ""
// when root is not the top of a git checkout or git is not installed.
func checkout(root string) (commit string, modified bool) {
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	// The prefix is the path from the top of the checkout: a package's source
	// unpacked somewhere inside another repository is not that repository.
	if prefix, err := git("rev-parse", "--show-prefix"); err != nil || prefix != "" {
		return "", false
	}
	commit, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", false
	}
	changes, err := git("status", "--porcelain", "--", ".", ":(exclude)"+buildFile)
	return commit, err != nil || changes != ""
}

func build(o options) (*manifest, error) {
	// The number is taken before anything is copied, so that the source in
	// the package holds the number the package has.
	number := 0
	if o.version == "" {
		var err error
		if number, err = nextBuild(o.root); err != nil {
			return nil, err
		}
		o.version = fmt.Sprintf("%s-b%d", release, number)
	}
	if o.out == "" {
		o.out = filepath.Join(o.root, "dist", fmt.Sprintf("tpz-%s-%s-%s", o.version, runtime.GOOS, runtime.GOARCH))
	}
	if o.log == nil {
		o.log = func(string, ...any) {}
	}
	// The full install packages built before there was one package (task 55)
	// are kept as a record: never empty one.
	if _, err := os.Stat(filepath.Join(o.out, "toolchain")); err == nil {
		return nil, fmt.Errorf("%s is an older full install package: name another version or folder, or move it away", o.out)
	}
	if err := os.RemoveAll(o.out); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return nil, err
	}
	commit, modified := checkout(o.root)
	m := &manifest{Name: "Ten Point Zero", Version: o.version, Build: number, Commit: commit, Modified: modified, OS: runtime.GOOS, Arch: runtime.GOARCH, Built: time.Now().UTC().Round(time.Second), Go: runtime.Version(), StoreFormat: store.FormatVersion, Out: o.out, Files: map[string]string{}}
	exe := "tpz"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}

	// 1. The client applications, built when Node is at hand and dist is
	// missing; the binary embeds dist (1.1).
	node := filepath.Join(o.root, "tools", "node")
	if _, err := os.Stat(filepath.Join(o.root, "web", "dist", "index.html")); err != nil {
		if _, nerr := os.Stat(node); nerr != nil {
			return nil, fmt.Errorf("web/dist is not built and tools/node is missing: run node build.mjs in web/ first")
		}
		o.log("building the client applications")
		cmd := exec.Command(filepath.Join(node, "node"+exeSuffix()), "build.mjs")
		cmd.Dir = filepath.Join(o.root, "web")
		cmd.Env = append(os.Environ(), "PATH="+node+string(os.PathListSeparator)+os.Getenv("PATH"))
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("building the client: %v\n%s", err, out)
		}
	}
	o.log("building %s %s", exe, o.version)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.Version="+o.version, "-o", filepath.Join(o.out, exe), "./cmd/tpz")
	cmd.Dir = o.root
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("go build: %v\n%s", err, out)
	}

	// 2. Documentation, the specification and the example inputs.
	for _, d := range []string{"docs", "examples"} {
		if err := copyTree(filepath.Join(o.root, d), filepath.Join(o.out, d)); err != nil {
			return nil, err
		}
	}
	// The specification is kept in specs/, outside the repository: a checkout
	// without it packages everything else.
	if _, err := os.Stat(filepath.Join(o.root, "specs")); err != nil {
		o.log("no specs folder: leaving the specification out")
	} else {
		for _, f := range []string{"requirements.md", "design.md", "stack.md", "tasks.md", "tasks-done.md"} {
			if err := copyFile(filepath.Join(o.root, "specs", f), filepath.Join(o.out, "docs", "spec", f)); err != nil {
				return nil, err
			}
		}
	}
	// The licence, and the notices for the third-party software inside the
	// program (tools/notices), go with every copy of it.
	for _, f := range licenceFiles {
		if err := copyFile(filepath.Join(o.root, f), filepath.Join(o.out, f)); err != nil {
			return nil, fmt.Errorf("%w (the notices are written by go run ./tools/notices)", err)
		}
	}
	// The shipped ruleset definitions, for reading; the binary embeds them.
	if err := copyTree(filepath.Join(o.root, "internal", "catalog", "definitions"), filepath.Join(o.out, "rulesets")); err != nil {
		return nil, err
	}

	// 3. The source the program was built from, which goes with every copy
	// of it (LICENSE), as one archive.
	o.log("archiving the source")
	if err := writeZip(filepath.Join(o.out, sourceZip), func(zw *zip.Writer) error { return addSource(zw, o.root) }); err != nil {
		return nil, fmt.Errorf("%s: %w", sourceZip, err)
	}

	// 4. The scripts and the readme.
	if err := os.WriteFile(filepath.Join(o.out, "install.ps1"), []byte(installPS1), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(o.out, "install.sh"), []byte(installSH), 0o755); err != nil {
		return nil, err
	}
	// The sample competition (docs/sample-competition.md): the file is in
	// examples/, and these load it into a location of its own and serve it.
	if _, err := os.Stat(filepath.Join(o.out, "examples", sampleFile)); err != nil {
		return nil, fmt.Errorf("the sample competition is missing from examples: %w", err)
	}
	if err := os.WriteFile(filepath.Join(o.out, "sample.ps1"), []byte(samplePS1), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(o.out, "sample.sh"), []byte(sampleSH), 0o755); err != nil {
		return nil, err
	}
	// Bringing an existing installation to this version (1.8): the scripts
	// run "tpz update" from this folder. Batch files want CRLF line ends.
	if err := os.WriteFile(filepath.Join(o.out, "update.bat"), []byte(strings.ReplaceAll(updateBAT, "\n", "\r\n")), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(o.out, "update.sh"), []byte(updateSH), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(o.out, "README.txt"), []byte(readme(o.version, exe, m.Go)), 0o644); err != nil {
		return nil, err
	}

	// 5. The manifest: every file with its checksum, so that a copy can be
	// checked at the venue and an update can tell what changes (1.8).
	o.log("writing the manifest")
	err := filepath.WalkDir(o.out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(o.out, p)
		rel = filepath.ToSlash(rel)
		if rel == "manifest.json" {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		m.Bytes += fi.Size()
		sum, err := digest(p)
		if err != nil {
			return err
		}
		m.Files[rel] = sum
		return nil
	})
	if err != nil {
		return nil, err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(o.out, "manifest.json"), b, 0o644); err != nil {
		return nil, err
	}
	if o.zip {
		o.log("zipping")
		if err := writeZip(o.out+".zip", func(zw *zip.Writer) error { return addTree(zw, o.out, zipFolder, nil) }); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		return copyFile(p, target)
	})
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, fi.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func digest(p string) (string, error) {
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

// writeZip creates the zip called name and has fill put the files in it.
func writeZip(name string, fill func(*zip.Writer) error) error {
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	if err := fill(zw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return f.Close()
}

// addSource puts the source at root into zw, in the folder src: the Go
// module and the web sources, with the built client applications the program
// embeds and without the installed web packages, which a build fetches; and
// the tools that made what is committed or packaged, the generator of the
// IWUF 2024 definitions among them, since a change to those tables is made
// there.
func addSource(zw *zip.Writer, root string) error {
	for _, f := range append([]string{"go.mod", "go.sum"}, licenceFiles...) {
		if err := addFile(zw, filepath.Join(root, f), "src/"+f); err != nil {
			return err
		}
	}
	skipWeb := func(rel string) bool {
		return strings.HasPrefix(rel, "node_modules") || strings.HasPrefix(rel, "test-results") || strings.HasPrefix(rel, "playwright-report")
	}
	if err := addTree(zw, filepath.Join(root, "web"), "src/web", skipWeb); err != nil {
		return err
	}
	for _, d := range []string{"cmd", "internal", "tools/package", "tools/notices", "tools/iwuf-tables"} {
		if err := addTree(zw, filepath.Join(root, filepath.FromSlash(d)), "src/"+d, nil); err != nil {
			return err
		}
	}
	return nil
}

// addTree puts dir's files into zw, inside the folder called name. skip, when
// it is given, says which paths below dir to leave out.
func addTree(zw *zip.Writer, dir, name string, skip func(rel string) bool) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if skip != nil && skip(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		return addFile(zw, p, name+"/"+filepath.ToSlash(rel))
	})
}

// addFile puts the file p into zw under name.
func addFile(zw *zip.Writer, p, name string) error {
	in, err := os.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(fi)
	if err != nil {
		return err
	}
	hdr.Name = name
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	return err
}

func readme(version, exe, goVersion string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, `Ten Point Zero %s

This one package is both the installation for a machine that has none and
the update for a machine that has one (UPDATE AN INSTALLATION, below).

Nothing here installs system-wide. Unpack this folder anywhere on the venue
machine (a folder on the main disk, not a network share) and run the program
from it. No internet access is needed at any point.

START THE SERVER

    %s serve

creates the competition location "competition" beside the program on first
run, prints the address devices open with its scannable code, and serves
every client application. The organizer application is at <address>/admin;
set the organizer account on first start, or restore a backup there.
See docs/competition-setup.md for the machine, the network and the power
settings, docs/operator-guide.md for the day, and docs/backup-and-swap.md
for backups and a replacement machine.

Other commands: %s (no arguments) lists them.

TRY IT WITH THE SAMPLE COMPETITION

    .\sample.ps1          (PowerShell)
    ./sample.sh           (Git Bash or a POSIX shell)

loads examples/sample-competition.yaml — invented names, two rings, all
three rulesets, 45 entries — into the folder "sample-competition" beside the
program, sets the seats, turns the all-around and public results on, and
starts the server over it. A real competition's location is never touched;
delete the folder to start over. docs/sample-competition.md walks through a
first routine, which needs only one device.

`, version, exe, exe)
	sb.WriteString(`UPDATE AN INSTALLATION THAT IS ALREADY THERE

This package brings an existing installation to this version and keeps the
version it had. Two ways:

  - From the organizer application, on the server machine's own browser:
    System, Software update, choose the zip. The server checks the package,
    says what will change, installs it and restarts by itself; devices
    reconnect on their own.
  - With the server stopped: unpack the zip to a folder of its own and run
    update.bat (or ./update.sh <installation folder>). It asks for the
    installation's folder and replaces only the files this package lists.

Every version's zip holds a folder called ` + zipFolder + `. Do not unpack a newer one
where the installation's folder is: it would write over the installation's
files and keep nothing to go back to.

Neither touches the competition's data. To go back to the version before:
stop the server and run "tpz update -rollback" in the installation. See
docs/competition-setup.md, "Updating the program".

CHECK THE COPY

manifest.json lists every file with its SHA-256. install.ps1 / install.sh
check that the program runs and print the start instructions; they change
nothing else.

THE SOURCE

` + sourceZip + ` holds the source this program was built from, with the client
applications already built (src/web/dist). Running the program needs none of
it, and the package carries nothing to build with. To build, unpack ` + sourceZip + `
in a copy of this folder on another machine, which makes the folder src.
Building needs Go ` + strings.TrimPrefix(goVersion, "go") + ` or later and, for the client applications, Node.js,
with internet access to fetch the dependencies the first time:

    cd src
    go build -o ../` + exe + ` ./cmd/tpz          # the server
    go test ./...                             # the Go tests
    cd web && npm install && node build.mjs   # the client applications

src/web/README.md describes the client applications and their scenarios.

LICENCE

Ten Point Zero is free software under the GNU General Public License,
version 3: see LICENSE. It comes with no warranty. Its source is in
` + sourceZip + `.
THIRD-PARTY-NOTICES.txt lists the third-party software inside the program
with each one's licence.
`)
	return sb.String()
}

// sampleFile is the sample competition under examples/.
const sampleFile = "sample-competition.yaml"

const samplePS1 = `# Loads the sample competition into its own location and serves it
# (docs\sample-competition.md). "sample.ps1 prepare" loads without serving;
# any other arguments go to "tpz serve".
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$tpz = "$here\tpz.exe"
$loc = "$here\sample-competition"
function Step { & $tpz @args; if ($LASTEXITCODE -ne 0) { Write-Error "tpz $($args -join ' ') failed"; exit 1 } }
Step import -location $loc "$here\examples\sample-competition.yaml"
Step seats -location $loc -ring ring-1 -judges 10
Step seats -location $loc -ring ring-2 -judges 5
Step setting -location $loc all_around true
Step setting -location $loc all_around_count 3
Step setting -location $loc all_around_minimum 2
Step setting -location $loc public_results true
Write-Host ""
Write-Host "The sample competition is in $loc"
if ($args.Count -gt 0 -and $args[0] -eq "prepare") {
  Write-Host "Start it with:  $tpz serve -location $loc"
  exit 0
}
Write-Host "Starting the server (Ctrl-C stops it). Open <address>/admin and set the account."
& $tpz serve -location $loc @args
`

const sampleSH = `#!/bin/sh
# Loads the sample competition into its own location and serves it
# (docs/sample-competition.md). "sample.sh prepare" loads without serving;
# any other arguments go to "tpz serve".
here="$(cd "$(dirname "$0")" && pwd)"
tpz="$here/tpz"
[ -x "$tpz" ] || tpz="$here/tpz.exe"
loc="$here/sample-competition"
set -e
"$tpz" import -location "$loc" "$here/examples/sample-competition.yaml"
"$tpz" seats -location "$loc" -ring ring-1 -judges 10
"$tpz" seats -location "$loc" -ring ring-2 -judges 5
"$tpz" setting -location "$loc" all_around true
"$tpz" setting -location "$loc" all_around_count 3
"$tpz" setting -location "$loc" all_around_minimum 2
"$tpz" setting -location "$loc" public_results true
echo
echo "The sample competition is in $loc"
if [ "$1" = "prepare" ]; then
  echo "Start it with:  $tpz serve -location $loc"
  exit 0
fi
echo "Starting the server (Ctrl-C stops it). Open <address>/admin and set the account."
exec "$tpz" serve -location "$loc" "$@"
`

const updateBAT = `@echo off
rem update.bat [installation folder]
rem
rem Brings an existing Ten Point Zero installation to the version in this
rem folder. Stop the server first. Only the files this package lists are
rem replaced; the competition's data is not touched, and the version the
rem installation had is kept ("tpz update -rollback" there puts it back).
rem
rem With no folder given: unpacked inside an installation, it offers that
rem one; otherwise it asks.
setlocal EnableExtensions
set "RC=1"
set "HERE=%~dp0"
set "TARGET=%~1"
if defined TARGET goto apply

set "GUESS="
if exist "%HERE%..\tpz.exe" if exist "%HERE%..\manifest.json" for %%d in ("%HERE%..") do set "GUESS=%%~fd"
if not defined GUESS goto ask
echo An installation is in the folder above this one:
echo     %GUESS%
set "ANSWER="
set /p "ANSWER=Update it? [Y/n] "
if /i "%ANSWER%"=="n" goto ask
set "TARGET=%GUESS%"
goto apply

:ask
echo.
echo Type the folder of the installation to update (the one holding tpz.exe),
echo or drag that folder onto this window, then press Enter.
set "TARGET="
set /p "TARGET=Installation folder: "
if not defined TARGET goto done
set "TARGET=%TARGET:"=%"

:apply
if "%TARGET:~-1%"=="\" set "TARGET=%TARGET:~0,-1%"
echo.
"%HERE%tpz.exe" update "%TARGET%"
set "RC=%ERRORLEVEL%"

:done
rem Keep the window open when started by a double-click: Explorer runs
rem cmd /c ""path" " and the trailing space tells that from a shell's own call.
set "CCL=%cmdcmdline:"=%"
if "%CCL:~-1%"==" " echo %CCL% | findstr /i /c:"%~nx0" >nul && pause
exit /b %RC%
`

const updateSH = `#!/bin/sh
# update.sh <installation folder>
#
# Brings an existing Ten Point Zero installation to the version in this
# folder. Stop the server first. Only the files this package lists are
# replaced; the competition's data is not touched, and the version the
# installation had is kept ("tpz update -rollback" there puts it back).
here="$(cd "$(dirname "$0")" && pwd)"
tpz="$here/tpz"
[ -x "$tpz" ] || tpz="$here/tpz.exe"
if [ $# -eq 0 ]; then
  echo "usage: $0 <installation folder>" >&2
  exit 2
fi
exec "$tpz" update "$@"
`

const installPS1 = `# Checks the package and prints how to start. Installs nothing system-wide.
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
& "$here\tpz.exe" rulesets
if ($LASTEXITCODE -ne 0) { Write-Error "the program did not run"; exit 1 }
Write-Host ""
Write-Host "Ready. Start the server with:"
Write-Host "    $here\tpz.exe serve"
Write-Host "and open the address it prints. See README.txt and docs\."
`

const installSH = `#!/bin/sh
# Checks the package and prints how to start. Installs nothing system-wide.
here="$(cd "$(dirname "$0")" && pwd)"
"$here/tpz" rulesets || { echo "the program did not run" >&2; exit 1; }
echo
echo "Ready. Start the server with:"
echo "    $here/tpz serve"
echo "and open the address it prints. See README.txt and docs/."
`
