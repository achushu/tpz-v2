// Command package assembles the server install package (task 53; 1.1, 1.4,
// 1.5, C1, stack.md S9): the built tpz binary with the client applications
// and rulesets embedded, the documentation and example files with a sample
// competition and a script that loads and serves it, and — unless skipped — everything a venue machine needs to build from source or run
// the end-to-end scenarios with no internet access: the Go toolchain, the
// module cache with every dependency, the portable Node under tools/node
// and the web sources with their installed packages. The package installs
// nothing system-wide: it is a folder, and an environment script points a
// shell at it.
//
//	go run ./tools/package [-out <folder>] [-version <v>] [-skip-toolchain] [-skip-node] [-zip]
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
	"sort"
	"strings"
	"time"
)

type options struct {
	root          string
	out           string
	version       string
	skipToolchain bool
	skipNode      bool
	zip           bool
	log           func(format string, args ...any)
}

func main() {
	var o options
	flag.StringVar(&o.out, "out", "", "the package folder (default dist/tpz-<version>-<os>-<arch>)")
	flag.StringVar(&o.version, "version", "", "the version stamped into the binary (default v2.0.0-<date>)")
	flag.BoolVar(&o.skipToolchain, "skip-toolchain", false, "leave out the Go toolchain and module cache")
	flag.BoolVar(&o.skipNode, "skip-node", false, "leave out the portable Node and the web packages")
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

// manifest describes the package.
type manifest struct {
	Name      string            `json:"name"`
	Version   string            `json:"version"`
	OS        string            `json:"os"`
	Arch      string            `json:"arch"`
	Built     time.Time         `json:"built"`
	Go        string            `json:"go"`
	Toolchain bool              `json:"toolchain"`
	Node      bool              `json:"node"`
	Out       string            `json:"-"`
	Bytes     int64             `json:"bytes"`
	Files     map[string]string `json:"files"` // path -> sha256
}

// licenceFiles are the program's licence and the notices for the third-party
// software inside it, at the root of the repository.
var licenceFiles = []string{"LICENSE", "THIRD-PARTY-NOTICES.txt"}

func build(o options) (*manifest, error) {
	if o.version == "" {
		o.version = "v2.0.0-" + time.Now().Format("20060102")
	}
	if o.out == "" {
		o.out = filepath.Join(o.root, "dist", fmt.Sprintf("tpz-%s-%s-%s", o.version, runtime.GOOS, runtime.GOARCH))
	}
	if o.log == nil {
		o.log = func(string, ...any) {}
	}
	if err := os.RemoveAll(o.out); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return nil, err
	}
	m := &manifest{Name: "Ten Point Zero", Version: o.version, OS: runtime.GOOS, Arch: runtime.GOARCH, Built: time.Now().UTC().Round(time.Second), Go: runtime.Version(), Toolchain: !o.skipToolchain, Node: !o.skipNode, Out: o.out, Files: map[string]string{}}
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
		if err := copyTree(filepath.Join(o.root, d), filepath.Join(o.out, d), nil); err != nil {
			return nil, err
		}
	}
	// The specification is kept in specs/, outside the repository: a checkout
	// without it packages everything else.
	if _, err := os.Stat(filepath.Join(o.root, "specs")); err != nil {
		o.log("no specs folder: leaving the specification out")
	} else {
		for _, f := range []string{"requirements.md", "design.md", "stack.md", "tasks.md"} {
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
	if err := copyTree(filepath.Join(o.root, "internal", "catalog", "definitions"), filepath.Join(o.out, "rulesets"), nil); err != nil {
		return nil, err
	}

	// 3. The source, for a machine that must build it (S9): the Go module and
	// the web sources, with the installed web packages unless Node is left out.
	o.log("copying the source")
	skipWeb := func(rel string) bool {
		if strings.HasPrefix(rel, "node_modules") && o.skipNode {
			return true
		}
		return strings.HasPrefix(rel, "test-results") || strings.HasPrefix(rel, "playwright-report")
	}
	for _, f := range append([]string{"go.mod", "go.sum"}, licenceFiles...) {
		if err := copyFile(filepath.Join(o.root, f), filepath.Join(o.out, "src", f)); err != nil {
			return nil, err
		}
	}
	for _, d := range []string{"cmd", "internal"} {
		if err := copyTree(filepath.Join(o.root, d), filepath.Join(o.out, "src", d), nil); err != nil {
			return nil, err
		}
	}
	if err := copyTree(filepath.Join(o.root, "web"), filepath.Join(o.out, "src", "web"), skipWeb); err != nil {
		return nil, err
	}
	for _, d := range []string{"package", "notices"} {
		if err := copyTree(filepath.Join(o.root, "tools", d), filepath.Join(o.out, "src", "tools", d), nil); err != nil {
			return nil, err
		}
	}

	// 4. The Go toolchain and every module the build needs, taken from this
	// machine's copies so that nothing is fetched (1.5).
	if !o.skipToolchain {
		goroot := strings.TrimSpace(goEnv(o.root, "GOROOT"))
		o.log("copying the Go toolchain from %s", goroot)
		if err := copyTree(goroot, filepath.Join(o.out, "toolchain", "go"), func(rel string) bool {
			return strings.HasPrefix(rel, "test") || strings.HasPrefix(rel, filepath.Join("src", "cmd", "vendor")) && false
		}); err != nil {
			return nil, err
		}
		modcache := strings.TrimSpace(goEnv(o.root, "GOMODCACHE"))
		o.log("filling the module cache from %s", modcache)
		// The packaged toolchain does the download: the system's go may be an
		// older release that only reaches this version by switching
		// toolchains, which GOTOOLCHAIN=local forbids.
		packagedGo := filepath.Join(o.out, "toolchain", "go", "bin", "go"+exeSuffix())
		dl := exec.Command(packagedGo, "mod", "download")
		dl.Dir = filepath.Join(o.out, "src")
		dl.Env = append(os.Environ(),
			"GOROOT="+filepath.Join(o.out, "toolchain", "go"),
			"GOMODCACHE="+filepath.Join(o.out, "toolchain", "gomodcache"),
			"GOPROXY=file:///"+filepath.ToSlash(filepath.Join(modcache, "cache", "download")),
			"GOSUMDB=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")
		if out, err := dl.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("go mod download into the package: %v\n%s", err, out)
		}
	}

	// 5. The portable Node (web/README.md).
	if !o.skipNode {
		if _, err := os.Stat(node); err == nil {
			o.log("copying the portable Node")
			if err := copyTree(node, filepath.Join(o.out, "tools", "node"), nil); err != nil {
				return nil, err
			}
		} else {
			m.Node = false
		}
	}

	// 6. The scripts and the readme.
	if err := os.WriteFile(filepath.Join(o.out, "env.ps1"), []byte(envPS1), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(o.out, "env.sh"), []byte(envSH), 0o755); err != nil {
		return nil, err
	}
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
	if err := os.WriteFile(filepath.Join(o.out, "README.txt"), []byte(readme(o.version, exe, !o.skipToolchain, m.Node)), 0o644); err != nil {
		return nil, err
	}

	// 7. The manifest: every file with its checksum, so that a copy can be
	// checked at the venue.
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
		if strings.HasPrefix(rel, "toolchain/") || strings.HasPrefix(rel, "tools/node/") || strings.Contains(rel, "/node_modules/") {
			m.Files[rel] = "" // listed, not summed: thousands of files
			return nil
		}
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
		if err := zipDir(o.out, o.out+".zip"); err != nil {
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

func goEnv(dir, key string) string {
	cmd := exec.Command("go", "env", key)
	cmd.Dir = dir
	out, _ := cmd.Output()
	return string(out)
}

func copyTree(src, dst string, skip func(rel string) bool) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		if skip != nil && skip(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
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

func zipDir(dir, name string) error {
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	var paths []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			paths = append(paths, p)
		}
		return err
	})
	sort.Strings(paths)
	base := filepath.Base(dir)
	for _, p := range paths {
		rel, _ := filepath.Rel(dir, p)
		fi, err := os.Stat(p)
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(fi)
		if err != nil {
			return err
		}
		hdr.Name = base + "/" + filepath.ToSlash(rel)
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		in.Close()
		if err != nil {
			return err
		}
	}
	return zw.Close()
}

func readme(version, exe string, toolchain, node bool) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, `Ten Point Zero %s — server install package

Nothing here installs system-wide. Unpack this folder anywhere on the venue
machine (a folder on the main disk, not a network share) and run the program
from it. No internet access is needed at any point.

START THE SERVER

    %s serve

creates the competition location "competition" beside the program on first
run, prints the address devices open with its scannable code, and serves
every client application. The organizer application is at <address>/organizer;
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
	if toolchain || node {
		sb.WriteString(`BUILD FROM SOURCE OR RUN THE SCENARIOS

The package carries the toolchain the build and the end-to-end tests depend
on. In PowerShell:

    . .\env.ps1

or in Git Bash / a POSIX shell:

    . ./env.sh

puts the packaged Go and Node first on the PATH and points Go at the packaged
module cache (GOPROXY=off: nothing is fetched). Then:

    cd src
    go test ./...                                  # the Go tests
    go build -o ../tpz` + exeSuffix() + ` ./cmd/tpz          # the server
    cd web && node build.mjs                       # the client applications

The browser scenarios (web/e2e) run through the machine's installed Google
Chrome: node_modules/.bin/playwright test -c e2e/playwright.config.ts.
`)
	}
	sb.WriteString(`
CHECK THE COPY

manifest.json lists every file with its SHA-256 (the toolchain and Node
trees are listed without sums). install.ps1 / install.sh check that the
program runs and print the start instructions; they change nothing else.

LICENCE

Ten Point Zero is free software under the GNU General Public License,
version 3: see LICENSE. It comes with no warranty. Its source is in src/.
THIRD-PARTY-NOTICES.txt lists the third-party software inside the program
with each one's licence.
`)
	return sb.String()
}

const envPS1 = `# Points this PowerShell session at the packaged toolchain. Dot-source it:
#   . .\env.ps1
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
if (Test-Path "$here\toolchain\go\bin") {
  $env:GOROOT = "$here\toolchain\go"
  $env:GOMODCACHE = "$here\toolchain\gomodcache"
  $env:GOCACHE = "$here\.gocache"
  $env:GOFLAGS = "-mod=mod"
  $env:GOPROXY = "off"
  $env:GOSUMDB = "off"
  $env:GOTOOLCHAIN = "local"
  $env:PATH = "$here\toolchain\go\bin;$env:PATH"
}
if (Test-Path "$here\tools\node") { $env:PATH = "$here\tools\node;$env:PATH" }
$env:PATH = "$here;$env:PATH"
Write-Host "Ten Point Zero: environment set for $here"
`

const envSH = `# Points this shell at the packaged toolchain. Source it:
#   . ./env.sh
here="$(cd "$(dirname "${BASH_SOURCE:-$0}")" && pwd)"
if [ -d "$here/toolchain/go/bin" ]; then
  export GOROOT="$here/toolchain/go"
  export GOMODCACHE="$here/toolchain/gomodcache"
  export GOCACHE="$here/.gocache"
  export GOFLAGS="-mod=mod"
  export GOPROXY="off"
  export GOSUMDB="off"
  export GOTOOLCHAIN="local"
  export PATH="$here/toolchain/go/bin:$PATH"
fi
[ -d "$here/tools/node" ] && export PATH="$here/tools/node:$PATH"
export PATH="$here:$PATH"
echo "Ten Point Zero: environment set for $here"
`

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
Write-Host "Starting the server (Ctrl-C stops it). Open <address>/organizer and set the account."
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
echo "Starting the server (Ctrl-C stops it). Open <address>/organizer and set the account."
exec "$tpz" serve -location "$loc" "$@"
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
