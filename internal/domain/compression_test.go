package domain

import (
	"database/sql"
	"testing"
)

// The compression settings: each is on until the organizer turns it off, a
// value that is not a yes or no is refused, and removing a setting puts its
// default back.
func TestCompressionSettings(t *testing.T) {
	all := CompressionOptions{Files: true, WebSocket: true, Relay: true}
	if got := CompressionOptionsOf(nil); got != all {
		t.Errorf("with nothing set: %+v", got)
	}
	if got := CompressionOptionsOf(Settings{SettingCompressFiles: "off", SettingCompressRelay: 0.0}); got != all {
		t.Errorf("with values of another kind: %+v", got)
	}
	want := CompressionOptions{Files: true, WebSocket: false, Relay: false}
	if got := CompressionOptionsOf(Settings{SettingCompressWebSocket: false, SettingCompressRelay: false, SettingCompressFiles: true}); got != want {
		t.Errorf("set: %+v, want %+v", got, want)
	}

	f := newFixture(t)
	f.refuse(&CompetitionCreate{Name: "Lakeside Open", Settings: Settings{SettingCompressFiles: 1.0}}, CodeInvalid, "must be true or false")
	f.do(&CompetitionCreate{Name: "Lakeside Open"})
	read := func() CompressionOptions {
		var o CompressionOptions
		f.read(func(tx *sql.Tx) error {
			c, err := GetCompetition(tx)
			if err != nil || c == nil {
				t.Fatalf("competition: %v %v", c, err)
			}
			o = CompressionOptionsOf(c.Settings)
			return nil
		})
		return o
	}
	if got := read(); got != all {
		t.Errorf("a new competition: %+v", got)
	}
	for _, key := range compressionSettings {
		f.refuse(&CompetitionUpdate{Settings: Settings{key: "off"}}, CodeInvalid, "must be true or false")
	}
	f.do(&CompetitionUpdate{Settings: Settings{SettingCompressWebSocket: false}})
	if got := read(); got != (CompressionOptions{Files: true, WebSocket: false, Relay: true}) {
		t.Errorf("after turning one off: %+v", got)
	}
	f.do(&CompetitionUpdate{Settings: Settings{SettingCompressWebSocket: nil}})
	if got := read(); got != all {
		t.Errorf("after removing the setting: %+v", got)
	}
}
