package importer

import (
	"tpz/internal/compfile"
	"tpz/internal/domain"
)

// Export builds the competition's setup as a competition file (2.12): its
// labels, active rings, competitors, active events and active entries in
// running order, with declared content. Imported into an empty competition
// it reproduces the setup; nothing of inputs, results or history is in it.
func Export(q domain.DB, source string) (*compfile.File, error) {
	comp, err := domain.GetCompetition(q)
	if err != nil {
		return nil, err
	}
	f := &compfile.File{Format: compfile.Format, Version: compfile.Version, Source: source}
	if comp != nil {
		f.Competition = &compfile.Competition{Name: comp.Name, Theme: comp.Theme}
	}
	labels, err := domain.GetLabels(q)
	if err != nil {
		return nil, err
	}
	if len(labels) > 0 {
		f.Labels = labels
	}
	rings, err := domain.ListRings(q)
	if err != nil {
		return nil, err
	}
	ringKey := map[string]string{}
	for _, r := range rings {
		ringKey[r.ID] = r.Key
		if r.Status == domain.StatusActive {
			f.Rings = append(f.Rings, compfile.Ring{Key: compfile.Text(r.Key), Name: r.Name})
		}
	}
	competitors, err := domain.ListCompetitors(q)
	if err != nil {
		return nil, err
	}
	compKey := map[string]string{}
	for _, c := range competitors {
		compKey[c.ID] = c.Key
		f.Competitors = append(f.Competitors, compfile.Competitor{
			Key: compfile.Text(c.Key), Name: c.Name, Bib: compfile.Text(c.Bib), Team: c.Team,
			Gender: c.Gender, AgeGroup: c.AgeGroup, Experience: c.Experience, Contact: c.Contact, PublicBibOnly: c.PublicBibOnly,
		})
	}
	events, err := domain.ListEvents(q, "")
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		if e.Status != domain.StatusActive {
			continue
		}
		pairing := e.PairingAllowed
		f.Events = append(f.Events, compfile.Event{
			Key: compfile.Text(e.Key), Name: e.Name, Ring: compfile.Text(ringKey[e.RingID]), Ruleset: e.Ruleset,
			Style: e.Style, Labels: copyLabels(e.Labels), Pairing: &pairing,
		})
		entries, err := domain.ListEntries(q, e.ID)
		if err != nil {
			return nil, err
		}
		for _, en := range entries {
			if en.Status != domain.StatusActive {
				continue
			}
			fe := compfile.Entry{Key: compfile.Text(en.Key), Event: compfile.Text(e.Key), Competitor: compfile.Text(compKey[en.CompetitorID])}
			if en.Declared != nil {
				fe.Declared = &compfile.Declared{}
				for _, s := range en.Declared {
					fe.Declared.Sections = append(fe.Declared.Sections, compfile.Text(s))
				}
			}
			f.Entries = append(f.Entries, fe)
		}
	}
	for i := range f.Events {
		if len(f.Events[i].Labels) == 0 {
			f.Events[i].Labels = nil
		}
	}
	return f, nil
}
