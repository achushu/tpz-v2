package gateway

import (
	"context"
	"database/sql"

	"tpz/internal/domain"
)

// What the server sends compressed, as the organizer set it
// (domain.CompressionOptionsOf): the applications' files, a device's
// connection, and the feed with what a relay sends on. The settings are read
// when the server starts and when a command changes the competition, and
// kept, because they are asked for with every file, connection and fetch.

// allCompressed is what holds until the settings were read, and with none.
var allCompressed = domain.CompressionOptionsOf(nil)

// Compression returns the compression settings in force.
func (g *Server) Compression() domain.CompressionOptions {
	if o := g.compression.Load(); o != nil {
		return *o
	}
	return allCompressed
}

// syncCompression reads the compression settings: at start, after a command
// on the competition and after a restore replaced the store. A read that
// fails leaves what was in force.
func (g *Server) syncCompression() {
	g.store.Read(context.Background(), func(tx *sql.Tx) error {
		c, err := domain.GetCompetition(tx)
		if err != nil {
			return err
		}
		o := allCompressed
		if c != nil {
			o = domain.CompressionOptionsOf(c.Settings)
		}
		g.compression.Store(&o)
		return nil
	})
}
