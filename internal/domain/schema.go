package domain

import "tpz/internal/store"

// schema creates the state tables for the entities of design §3 that this
// package manages. Later packages (seats, routines' inputs, results, …) add
// their own tables through the same model. Order columns are orderkey keys
// (5.9); every table with a record key has it unique.
var schema = []string{
	`CREATE TABLE IF NOT EXISTS competition (
		id       INTEGER PRIMARY KEY CHECK (id = 1),
		name     TEXT NOT NULL,
		theme    TEXT NOT NULL,
		status   TEXT NOT NULL,
		settings TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS labels (
		category TEXT NOT NULL,
		value    TEXT NOT NULL,
		pos      INTEGER NOT NULL,
		PRIMARY KEY (category, value)
	)`,
	`CREATE TABLE IF NOT EXISTS rings (
		id     TEXT PRIMARY KEY,
		key    TEXT NOT NULL UNIQUE,
		name   TEXT NOT NULL,
		ord    TEXT NOT NULL,
		status TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS competitors (
		id              TEXT PRIMARY KEY,
		key             TEXT NOT NULL UNIQUE,
		name            TEXT NOT NULL,
		bib             TEXT NOT NULL,
		team            TEXT NOT NULL,
		gender          TEXT NOT NULL,
		age_group       TEXT NOT NULL,
		experience      TEXT NOT NULL,
		contact         TEXT NOT NULL,
		public_bib_only INTEGER NOT NULL,
		status          TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS events (
		id              TEXT PRIMARY KEY,
		key             TEXT NOT NULL UNIQUE,
		name            TEXT NOT NULL,
		ring_id         TEXT NOT NULL REFERENCES rings(id),
		ord             TEXT NOT NULL,
		ruleset_id      TEXT NOT NULL,
		ruleset_version INTEGER NOT NULL,
		style           TEXT NOT NULL,
		labels          TEXT NOT NULL,
		pairing_allowed INTEGER NOT NULL,
		status          TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS entries (
		id            TEXT PRIMARY KEY,
		key           TEXT NOT NULL UNIQUE,
		event_id      TEXT NOT NULL REFERENCES events(id),
		competitor_id TEXT NOT NULL REFERENCES competitors(id),
		ord           TEXT NOT NULL,
		status        TEXT NOT NULL,
		declared      TEXT,
		UNIQUE (event_id, competitor_id)
	)`,
	`CREATE TABLE IF NOT EXISTS routines (
		id       TEXT PRIMARY KEY,
		entry_id TEXT NOT NULL UNIQUE REFERENCES entries(id),
		state    TEXT NOT NULL,
		attempt  INTEGER NOT NULL,
		review   INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE IF NOT EXISTS rulesets (
		id      TEXT NOT NULL,
		version INTEGER NOT NULL,
		source  TEXT NOT NULL,
		PRIMARY KEY (id, version)
	)`,
	`CREATE TABLE IF NOT EXISTS seats (
		id         TEXT PRIMARY KEY,
		ring_id    TEXT NOT NULL REFERENCES rings(id),
		kind       TEXT NOT NULL,
		number     INTEGER NOT NULL,
		judge_name TEXT NOT NULL,
		device     TEXT NOT NULL,
		UNIQUE (ring_id, kind, number)
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS seats_device ON seats(device) WHERE device <> ''`,
	`CREATE TABLE IF NOT EXISTS layouts (
		ring_id         TEXT NOT NULL REFERENCES rings(id),
		ruleset_id      TEXT NOT NULL,
		ruleset_version INTEGER NOT NULL,
		assignments     TEXT NOT NULL,
		PRIMARY KEY (ring_id, ruleset_id, ruleset_version)
	)`,
	`CREATE TABLE IF NOT EXISTS devices (
		id       TEXT PRIMARY KEY,
		label    TEXT NOT NULL,
		ring_id  TEXT NOT NULL,
		standby  INTEGER NOT NULL,
		language TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS pending_moves (
		device  TEXT PRIMARY KEY REFERENCES devices(id),
		seat_id TEXT NOT NULL REFERENCES seats(id),
		ring_id TEXT NOT NULL REFERENCES rings(id)
	)`,
	`CREATE TABLE IF NOT EXISTS cursors (
		ring_id    TEXT PRIMARY KEY REFERENCES rings(id),
		entry_id   TEXT NOT NULL,
		pair_id    TEXT NOT NULL,
		skip_entry TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS pairs (
		id         TEXT PRIMARY KEY,
		ring_id    TEXT NOT NULL REFERENCES rings(id),
		entry_a    TEXT NOT NULL REFERENCES entries(id),
		entry_b    TEXT NOT NULL REFERENCES entries(id),
		position_a TEXT NOT NULL,
		position_b TEXT NOT NULL,
		formed_by  TEXT NOT NULL,
		active     INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS scores (
		id         TEXT PRIMARY KEY,
		entry_id   TEXT NOT NULL REFERENCES entries(id),
		panel      TEXT NOT NULL,
		position   TEXT NOT NULL,
		value      TEXT NOT NULL,
		seat_id    TEXT NOT NULL,
		device     TEXT NOT NULL,
		judge_name TEXT NOT NULL,
		on_behalf  TEXT NOT NULL,
		reopened   INTEGER NOT NULL DEFAULT 0,
		superseded TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX IF NOT EXISTS scores_entry ON scores(entry_id, panel, position)`,
	`CREATE TABLE IF NOT EXISTS marks (
		id         TEXT PRIMARY KEY,
		entry_id   TEXT NOT NULL REFERENCES entries(id),
		panel      TEXT NOT NULL,
		position   TEXT NOT NULL,
		seat_id    TEXT NOT NULL,
		device     TEXT NOT NULL,
		judge_name TEXT NOT NULL,
		at_run     TEXT NOT NULL,
		at_mono    INTEGER NOT NULL,
		at_wall    INTEGER NOT NULL,
		code       TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS marks_entry ON marks(entry_id, panel, position)`,
	`CREATE TABLE IF NOT EXISTS dones (
		entry_id   TEXT NOT NULL REFERENCES entries(id),
		panel      TEXT NOT NULL,
		position   TEXT NOT NULL,
		seat_id    TEXT NOT NULL,
		device     TEXT NOT NULL,
		judge_name TEXT NOT NULL,
		PRIMARY KEY (entry_id, panel, position)
	)`,
	`CREATE TABLE IF NOT EXISTS checklists (
		id         TEXT PRIMARY KEY,
		entry_id   TEXT NOT NULL REFERENCES entries(id),
		panel      TEXT NOT NULL,
		position   TEXT NOT NULL,
		seat_id    TEXT NOT NULL,
		device     TEXT NOT NULL,
		judge_name TEXT NOT NULL,
		outcomes   TEXT NOT NULL,
		reopened   INTEGER NOT NULL DEFAULT 0,
		superseded TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX IF NOT EXISTS checklists_entry ON checklists(entry_id, panel, position)`,
	// A checklist as its judge has marked it, kept through a submission for a reopen (9.2, 9.6).
	`CREATE TABLE IF NOT EXISTS checklist_drafts (
		entry_id   TEXT NOT NULL REFERENCES entries(id),
		panel      TEXT NOT NULL,
		position   TEXT NOT NULL,
		seat_id    TEXT NOT NULL,
		judge_name TEXT NOT NULL,
		outcomes   TEXT NOT NULL,
		PRIMARY KEY (entry_id, panel, position)
	)`,
	`CREATE TABLE IF NOT EXISTS adjustments (
		id       TEXT PRIMARY KEY,
		entry_id TEXT NOT NULL REFERENCES entries(id),
		code     TEXT NOT NULL,
		value    TEXT NOT NULL,
		reason   TEXT NOT NULL,
		by_kind  TEXT NOT NULL,
		by_id    TEXT NOT NULL,
		removed  INTEGER NOT NULL DEFAULT 0
	)`,
	// A routine's adjustments are read with its other inputs for every view
	// of its ring (22.3). An existing location gains the index when it is
	// opened: the store creates what is missing of the schema.
	`CREATE INDEX IF NOT EXISTS adjustments_entry ON adjustments(entry_id)`,
	`CREATE TABLE IF NOT EXISTS results (
		id              TEXT PRIMARY KEY,
		entry_id        TEXT NOT NULL REFERENCES entries(id),
		seq             INTEGER NOT NULL,
		value           TEXT NOT NULL,
		components      TEXT NOT NULL,
		explanation     TEXT NOT NULL,
		ruleset_id      TEXT NOT NULL,
		ruleset_version INTEGER NOT NULL,
		duration_ms     INTEGER,
		status          TEXT NOT NULL,
		published_wall  INTEGER NOT NULL,
		by_kind         TEXT NOT NULL,
		by_id           TEXT NOT NULL,
		reason          TEXT NOT NULL DEFAULT '',
		tie_values      TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX IF NOT EXISTS results_entry ON results(entry_id, seq)`,
	`CREATE TABLE IF NOT EXISTS tie_resolutions (
		id      TEXT PRIMARY KEY,
		scope   TEXT NOT NULL,
		members TEXT NOT NULL,
		entries TEXT NOT NULL,
		reason  TEXT NOT NULL,
		by_kind TEXT NOT NULL,
		by_id   TEXT NOT NULL,
		removed INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE IF NOT EXISTS display_queue (
		ring_id        TEXT NOT NULL REFERENCES rings(id),
		pos            INTEGER NOT NULL,
		result_id      TEXT NOT NULL,
		entry_id       TEXT NOT NULL,
		published_wall INTEGER NOT NULL,
		PRIMARY KEY (ring_id, pos)
	)`,
	`CREATE TABLE IF NOT EXISTS timers (
		entry_id      TEXT PRIMARY KEY REFERENCES entries(id),
		start_run     TEXT NOT NULL,
		start_mono    INTEGER NOT NULL,
		start_wall    INTEGER NOT NULL,
		start_by_kind TEXT NOT NULL,
		start_by      TEXT NOT NULL,
		stop_run      TEXT,
		stop_mono     INTEGER,
		stop_wall     INTEGER,
		stop_by_kind  TEXT,
		stop_by       TEXT
	)`,
	`CREATE TABLE IF NOT EXISTS breaks (
		id        TEXT PRIMARY KEY,
		ring_id   TEXT NOT NULL REFERENCES rings(id),
		label     TEXT NOT NULL,
		from_wall INTEGER NOT NULL,
		for_ns    INTEGER NOT NULL,
		removed   INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE IF NOT EXISTS display_modes (
		ring_id TEXT PRIMARY KEY REFERENCES rings(id),
		mode    TEXT NOT NULL,
		message TEXT NOT NULL DEFAULT ''
	)`,
}

// asideTables are the domain's own aside tables (store.Aside): the device
// identity secrets' hashes, written by the gateway when a device is issued
// its identity (4.6, 21.6).
var asideTables = []store.AsideTable{
	{Name: "device_secrets", Create: `CREATE TABLE IF NOT EXISTS device_secrets (
		device_id TEXT PRIMARY KEY,
		hash      TEXT NOT NULL
	)`},
	// Relay keys (25.5): the key itself is held only by the relay; its
	// hash, name and fetch record live here, outside the audit trail.
	{Name: "relay_keys", Create: `CREATE TABLE IF NOT EXISTS relay_keys (
		id            TEXT PRIMARY KEY,
		name          TEXT NOT NULL,
		hash          TEXT NOT NULL UNIQUE,
		created       INTEGER NOT NULL,
		revoked       INTEGER,
		last_fetch    INTEGER,
		last_revision INTEGER NOT NULL DEFAULT 0
	)`},
}
