// Competitors (39.1; 13.1): add, edit, merge, and enter in an event. Each
// event a competitor is entered in leads to its card on the events board,
// where the running order lives (20.14).
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button, Confirm, Modal } from '../../../shared/ui';
import type { CompetitorRecord as Competitor } from '../../../shared/orgtypes';
import { command, enter, labelCategories, newID, slug, state } from '../org';
import { CompetitorChoice } from '../choice';

export function RosterPage() {
  const s = useStore(state);
  const m = s.manage!;
  const competitors = m.competitors || [];
  const [filter, setFilter] = useState('');
  const [editing, setEditing] = useState<Competitor | null>(null);
  const [adding, setAdding] = useState(false);
  const [merge, setMerge] = useState<{ from: Competitor; into: string } | null>(null);
  const [showRetired, setShowRetired] = useState(false);
  const shown = competitors.filter((c) => (showRetired || c.status === 'active') && (!filter || (c.name + ' ' + c.bib + ' ' + c.team).toLowerCase().includes(filter.toLowerCase())));
  const events = (m.events || []).filter((e) => e.status === 'active');
  // The events of each competitor, from one pass over the entries.
  const entered = new Map<string, typeof events>();
  for (const e of events) for (const x of e.entries || []) if (x.status === 'active') entered.set(x.competitor, (entered.get(x.competitor) || []).concat(e));
  // Any entry of the competitor's, withdrawn too: a competitor has one in an event.
  const inEvent = (e: typeof events[number], id: string) => (e.entries || []).some((x) => x.competitor === id);
  return (
    <div class="page roster" data-testid="roster">
      <section class="card">
        <div class="row-fields">
          <h2>{t('org.roster.title')} <small class="muted">{shown.length}</small></h2>
          <input type="search" placeholder={t('org.roster.filter')} value={filter} onInput={(e) => setFilter((e.target as HTMLInputElement).value)} data-testid="roster-filter" />
          <label><input type="checkbox" checked={showRetired} onChange={(e) => setShowRetired((e.target as HTMLInputElement).checked)} /> {t('org.roster.retired')}</label>
          <Button kind="primary" onClick={() => setAdding(true)} testid="competitor-add">{t('org.roster.add')}</Button>
        </div>
        <table class="board" data-testid="competitors">
          <thead><tr><th>{t('org.roster.name')}</th><th>{t('org.roster.bib')}</th><th>{t('org.roster.team')}</th>{labelCategories.map((c) => <th key={c.key}>{t('org.label.' + c.field)}</th>)}<th>{t('org.roster.entries')}</th><th /></tr></thead>
          <tbody>
            {shown.map((c) => (
              <tr key={c.id} data-testid={'competitor-' + c.key} class={c.status !== 'active' ? 'retired' : ''}>
                <td>{c.name} {c.status !== 'active' ? <small class="muted">({c.status})</small> : null}</td>
                <td>{c.bib}</td><td>{c.team}</td>
                {labelCategories.map((cat) => <td key={cat.key}>{c[cat.field]}</td>)}
                <td class="muted entered">
                  {(entered.get(c.id) || []).map((e, i) => [i ? ', ' : '', <a key={e.id} href={'#events/' + e.key} data-testid={'entered-' + e.key}>{e.name}</a>])}
                  {c.status === 'active' ? (
                    <select value="" onChange={(ev) => { const e = events.find((o) => o.id === (ev.target as HTMLSelectElement).value); if (e) void enter(e, c); }} data-testid={'enter-' + c.key} aria-label={t('org.roster.enter')}>
                      <option value="">{t('org.roster.enter')}</option>
                      {events.filter((e) => !inEvent(e, c.id)).map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
                    </select>
                  ) : null}
                </td>
                <td>
                  <Button onClick={() => setEditing(c)} testid={'edit-' + c.key}>{t('org.edit')}</Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      {adding || editing ? (
        <CompetitorForm competitor={editing} labels={m.labels} onClose={() => { setAdding(false); setEditing(null); }}
          onMerge={editing && editing.status === 'active' ? () => { const from = editing; setEditing(null); setMerge({ from, into: '' }); } : undefined} />
      ) : null}
      {merge ? (
        <Confirm title={t('org.roster.merge.title', { name: merge.from.name })} text={t('org.roster.merge.text')} yes={t('org.roster.merge')} danger testid="merge-dialog"
          onNo={() => setMerge(null)}
          onYes={() => { if (!merge.into) return; const mm = merge; setMerge(null); void command('competitor.merge', mm.into, { into: mm.into, from: mm.from.id }); }}>
          <label class="field"><span>{t('org.roster.merge.into')}</span>
            <CompetitorChoice competitors={competitors.filter((c) => c.id !== merge.from.id && c.status === 'active')} value={merge.into} onChange={(into) => setMerge({ ...merge, into })} placeholder="—" testid="merge-into" /></label>
        </Confirm>
      ) : null}
    </div>
  );
}

/**
 * A competitor added or edited. Merging one into another starts here too
 * (13.1), in the form of the competitor that is to go: it closes the form,
 * what was typed in it unsaved, and opens the merge's own dialog.
 */
function CompetitorForm(props: { competitor: Competitor | null; labels: Record<string, string[]>; onClose: () => void; onMerge?: () => void }) {
  const c = props.competitor;
  const [v, setV] = useState<Record<string, string>>({
    key: c ? c.key : '', name: c ? c.name : '', bib: c ? c.bib : '', team: c ? c.team : '', gender: c ? c.gender : '',
    age_group: c ? c.age_group : '', experience: c ? c.experience : '', contact: c ? c.contact : '',
  });
  const [publicBibOnly, setPublicBibOnly] = useState(c ? c.public_bib_only : false);
  const set = (k: string, val: string) => setV({ ...v, [k]: val });
  const save = async () => {
    if (c) {
      const patch: Record<string, unknown> = { id: c.id };
      for (const k of Object.keys(v)) if (v[k] !== (c as unknown as Record<string, string>)[k]) patch[k] = v[k];
      if (publicBibOnly !== c.public_bib_only) patch.public_bib_only = publicBibOnly;
      const undoPatch: Record<string, unknown> = { id: c.id };
      for (const k of Object.keys(patch)) if (k !== 'id') undoPatch[k] = (c as unknown as Record<string, unknown>)[k];
      const a = await command('competitor.update', c.id, patch, { label: t('org.undo.edit', { name: c.name }), kind: 'competitor.update', target: c.id, payload: undoPatch });
      if (a.accepted) props.onClose();
    } else {
      const id = newID('c');
      const a = await command('competitor.create', id, { id, key: v.key || slug(v.name), name: v.name, bib: v.bib, team: v.team, gender: v.gender, age_group: v.age_group, experience: v.experience, contact: v.contact, public_bib_only: publicBibOnly });
      if (a.accepted) props.onClose();
    }
  };
  const labelSelect = (cat: string, field: string) => (
    <label class="field" key={field}><span>{t('org.label.' + field)}</span>
      <select value={v[field]} onChange={(e) => set(field, (e.target as HTMLSelectElement).value)} data-testid={'form-' + field}>
        <option value="">—</option>
        {(props.labels[cat] || []).map((l) => <option key={l} value={l}>{l}</option>)}
      </select></label>
  );
  return (
    <Modal form onClose={props.onClose} testid="competitor-form">
      <h2>{c ? t('org.roster.edit.title', { name: c.name }) : t('org.roster.add')}</h2>
      <div class="form-grid">
        <label class="field"><span>{t('org.roster.name')}</span><input type="text" value={v.name} onInput={(e) => set('name', (e.target as HTMLInputElement).value)} data-testid="form-name" /></label>
        <label class="field"><span>{t('org.roster.key')}</span><input type="text" value={v.key} onInput={(e) => set('key', (e.target as HTMLInputElement).value)} data-testid="form-key" placeholder={t('org.roster.key.auto')} /></label>
        <label class="field"><span>{t('org.roster.bib')}</span><input type="text" value={v.bib} onInput={(e) => set('bib', (e.target as HTMLInputElement).value)} data-testid="form-bib" /></label>
        <label class="field"><span>{t('org.roster.team')}</span><input type="text" value={v.team} onInput={(e) => set('team', (e.target as HTMLInputElement).value)} data-testid="form-team" /></label>
        {labelCategories.map((x) => labelSelect(x.key, x.field))}
        <label class="field"><span>{t('org.roster.contact')}</span><input type="text" value={v.contact} onInput={(e) => set('contact', (e.target as HTMLInputElement).value)} data-testid="form-contact" /></label>
        <label><input type="checkbox" checked={publicBibOnly} onChange={(e) => setPublicBibOnly((e.target as HTMLInputElement).checked)} /> {t('org.roster.public_bib_only')}</label>
      </div>
      <div class="actions">
        {c && props.onMerge ? <Button onClick={props.onMerge} testid={'merge-' + c.key}>{t('org.roster.merge.open')}</Button> : null}
        {c && props.onMerge ? <span class="spacer" /> : null}
        <Button onClick={props.onClose}>{t('head.cancel')}</Button>
        <Button kind="primary" disabled={!v.name.trim()} onClick={() => void save()} testid="form-save">{t('org.setup.save')}</Button>
      </div>
    </Modal>
  );
}
