package importer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// ErrNothingToApply is returned when a preview cannot be applied: file-level
// problems, or errors without ContinueWithErrors.
var ErrNothingToApply = errors.New("the import cannot be applied as previewed")

// Apply plans the file again inside one write transaction, so that it is
// matched against the state as it is at that moment, and submits every
// record the preview imports as one batch of management commands: all are
// accepted or none (2.4). It returns the preview it applied.
func Apply(ctx context.Context, s *store.Store, m *domain.Model, req domain.Request, src []byte, opts Options) (*Preview, []store.Entry, error) {
	var preview *Preview
	entries, err := s.Transact(ctx, func(tx *store.Tx) error {
		p, err := Plan(tx.Tx, m.Rulesets(), src, opts)
		if err != nil {
			return err
		}
		preview = p
		if !p.CanApply(opts) {
			return fmt.Errorf("%w: %s", ErrNothingToApply, p.whyNot(opts))
		}
		cmds := p.commands()
		if len(cmds) == 0 {
			return nil
		}
		_, err = m.SubmitTx(tx, req, cmds...)
		return err
	})
	if err != nil {
		return preview, nil, err
	}
	return preview, entries, nil
}

func (p *Preview) whyNot(opts Options) string {
	if len(p.Problems) > 0 {
		return strings.Join(p.Problems, "; ")
	}
	return fmt.Sprintf("%d record(s) have errors; fix them or continue without them", p.Counts[Error])
}

// Normalize folds a name for resemblance detection (2.8): case, spacing
// and accents are ignored.
func Normalize(name string) string {
	var sb strings.Builder
	space := false
	for _, r := range norm.NFD.String(name) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsSpace(r):
			space = true
			continue
		}
		if space && sb.Len() > 0 {
			sb.WriteByte(' ')
		}
		space = false
		sb.WriteRune(unicode.ToLower(r))
	}
	return sb.String()
}
