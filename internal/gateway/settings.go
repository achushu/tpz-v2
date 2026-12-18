package gateway

import (
	"context"
	"database/sql"

	"tpz/internal/domain"
)

// What the gateway keeps of the competition's settings, because it is asked
// for far more often than it changes: what is sent compressed (compress.go),
// asked for with every file, connection and fetch, and the displays' options,
// asked for with every command to tell whether a ring's display shows it
// (scopeOf; display-refresh-design.md §4).

// displayOptions returns the displays' options in force
// (domain.DisplayOptionsOf): the defaults until the settings were read, and
// with none.
func (g *Server) displayOptions() domain.DisplayOptions {
	if o := g.displays.Load(); o != nil {
		return *o
	}
	return domain.DisplayOptionsOf(nil)
}

// syncSettings reads the settings that are kept: at start, after a command on
// the competition (competition.create and competition.update are the only
// commands that write settings) and after a restore replaced the store. A read
// that fails leaves what was in force.
//
// Two commits are followed up at once, so what is kept is kept with the state
// of the log it was read at, and a read of an earlier state does not replace
// one of a later: the options would stay as they were before the last change,
// and with them a display could be passed over for what it shows now. A
// restore is into an empty location, so its log is never behind what was read
// before it.
func (g *Server) syncSettings() {
	g.store.Read(context.Background(), func(tx *sql.Tx) error {
		seq, err := revision(tx)
		if err != nil {
			return err
		}
		c, err := domain.GetCompetition(tx)
		if err != nil {
			return err
		}
		var settings domain.Settings // none: every option at its default
		if c != nil {
			settings = c.Settings
		}
		compression, displays := domain.CompressionOptionsOf(settings), domain.DisplayOptionsOf(settings)
		g.settings.Lock()
		defer g.settings.Unlock()
		if seq < g.settingsAt {
			return nil
		}
		g.settingsAt = seq
		g.compression.Store(&compression)
		g.displays.Store(&displays)
		return nil
	})
}
