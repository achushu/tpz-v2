package domain

// The organizer's settings for what the program sends compressed. Each is
// on unless the organizer turns it off, which is for a device or a network
// that turns out not to take it: nothing shown or decided depends on one
// (22.1, 22.2, 25.13).
const (
	// SettingCompressFiles sends the applications' files (pages, bundles,
	// the stylesheet, the text catalogs) as gzip to a browser that takes it.
	SettingCompressFiles = "compress_files"
	// SettingCompressWebSocket offers a device per-message compression on
	// its connection. A connection keeps what it agreed when it was made.
	SettingCompressWebSocket = "compress_websocket"
	// SettingCompressRelay sends the feed to a relay as gzip, and has the
	// relay send its state and its files to viewers the same way. A relay
	// learns it with the feed's answer (design §10.1).
	SettingCompressRelay = "compress_relay"
)

// compressionSettings are the keys above, for the check in prepare.
var compressionSettings = []string{SettingCompressFiles, SettingCompressWebSocket, SettingCompressRelay}

// CompressionOptions is what the organizer has set for compression.
type CompressionOptions struct {
	Files     bool
	WebSocket bool
	Relay     bool
}

// CompressionOptionsOf reads the compression settings: each is on where it
// is not set or not a yes or no.
func CompressionOptionsOf(s Settings) CompressionOptions {
	o := CompressionOptions{Files: true, WebSocket: true, Relay: true}
	for key, option := range map[string]*bool{SettingCompressFiles: &o.Files, SettingCompressWebSocket: &o.WebSocket, SettingCompressRelay: &o.Relay} {
		if b, ok := s[key].(bool); ok {
			*option = b
		}
	}
	return o
}

// checkCompression refuses a compression setting that is not a yes or no:
// CompressionOptionsOf would read it as on, so "off" as text would be stored
// and shown and turn nothing off.
func checkCompression(s Settings) error {
	for _, key := range compressionSettings {
		if v, set := s[key]; set && v != nil {
			if _, ok := v.(bool); !ok {
				return reject(CodeInvalid, "settings."+key, "%s must be true or false", key)
			}
		}
	}
	return nil
}
