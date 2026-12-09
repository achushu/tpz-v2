package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Peek reads a location's store format and its last log sequence without
// opening it as a store: nothing is created, upgraded or changed, and a
// format newer than this program's is read like any other. A location with
// no database gives format 0. Updating the program uses it to tell whether
// another version can open a competition and whether anything was accepted
// since a point in time (1.10, design §14).
func Peek(location string) (format int, lastSeq int64, err error) {
	path := filepath.Join(location, DatabaseFile)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	} else if err != nil {
		return 0, 0, err
	}
	db, err := openDB(path, true)
	if err != nil {
		return 0, 0, err
	}
	defer db.Close()
	ctx := context.Background()
	if format, err = formatVersion(ctx, db); err != nil || format == 0 {
		return 0, 0, err
	}
	err = db.QueryRowContext(ctx, "SELECT coalesce(max(seq), 0) FROM log").Scan(&lastSeq)
	return format, lastSeq, err
}

// DatabaseFiles lists the files of a location that make up its database:
// the database itself and, where a server did not close it, its journal.
func DatabaseFiles(location string) []string {
	var out []string
	for _, suffix := range []string{"", "-wal", "-shm"} {
		p := filepath.Join(location, DatabaseFile+suffix)
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}
