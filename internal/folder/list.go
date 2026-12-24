package folder

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Entry is a folder inside another.
type Entry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Listing is what the organizer chooses a folder of the server from (17.5).
type Listing struct {
	Path    string  `json:"path"`   // the folder listed; "" for the list of drives
	Parent  string  `json:"parent"` // the folder above; "" for the top
	Top     bool    `json:"top"`    // nothing is above this
	Folders []Entry `json:"folders"`
}

// List lists the folders inside a folder given by its full path, or for "" the
// top: the drives on Windows, the root elsewhere. Hidden folders are left out.
func List(dir string) (Listing, error) {
	tops := drives()
	if dir == "" {
		if tops != nil {
			return Listing{Top: true, Folders: tops}, nil
		}
		dir = "/"
	}
	if !filepath.IsAbs(dir) {
		return Listing{}, fmt.Errorf("%s is not a full path", dir)
	}
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Path: dir, Parent: filepath.Dir(dir), Folders: []Entry{}}
	if l.Parent == dir {
		l.Parent, l.Top = "", tops == nil
	}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), "$") {
			l.Folders = append(l.Folders, Entry{Name: e.Name(), Path: filepath.Join(dir, e.Name())})
		}
	}
	slices.SortFunc(l.Folders, func(a, b Entry) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return l, nil
}
