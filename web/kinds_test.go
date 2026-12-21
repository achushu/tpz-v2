package web_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"tpz/internal/domain"
)

// TestEveryCommandKindHasItsWords: the audit trail names a command in words
// (20.20), from the catalog's `org.kind.<kind>`. A kind without them is shown
// as the log holds it, which is right for a server newer than the page and
// wrong for a kind added here and forgotten there: every kind the domain
// registers has its words in both languages.
func TestEveryCommandKindHasItsWords(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		b, err := os.ReadFile(filepath.Join("text", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var catalog map[string]string
		if err := json.Unmarshal(b, &catalog); err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		for _, kind := range domain.Kinds() {
			if catalog["org.kind."+kind] == "" {
				t.Errorf("%s.json has no text for the command kind %q (org.kind.%s)", lang, kind, kind)
			}
		}
	}
}
