package gateway

import (
	"tpz/internal/domain"
)

// What the server sends compressed, as the organizer set it
// (domain.CompressionOptionsOf): the applications' files, a device's
// connection, and the feed with what a relay sends on. The settings are read
// when the server starts and when a command changes the competition, and
// kept (syncSettings), because they are asked for with every file, connection
// and fetch.

// allCompressed is what holds until the settings were read, and with none.
var allCompressed = domain.CompressionOptionsOf(nil)

// Compression returns the compression settings in force.
func (g *Server) Compression() domain.CompressionOptions {
	if o := g.compression.Load(); o != nil {
		return *o
	}
	return allCompressed
}
