// Competitors (39.1; 13.1): add, edit, merge; entries are managed on the
// events board, where running order lives.
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button, Confirm } from '../../../shared/ui';
import type { CompetitorRecord as Competitor } from '../../../shared/orgtypes';
import { command, newID, state } from '../org';

const categories: { key: 'gender' | 'age_group' | 'experience'; field: string }[] = [
  { key: 'gender', field: 'gender' }, { key: 'age_group', field: 'age_group' }, { key: 'experience', field: 'experience' },
];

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
  const entriesOf = (id: string) => (m.events || []).flatMap((e) => (e.entries || []).filter((x) => x.competitor === id && x.status === 'active').map((x) => e.name));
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
          <thead><tr><th>{t('org.roster.name')}</th><th>{t('org.roster.bib')}</th><th>{t('org.roster.team')}</th>{categories.map((c) => <th key={c.key}>{t('org.label.' + c.key)}</th>)}<th>{t('org.roster.entries')}</th><th /></tr></thead>
          <tbody>
            {shown.map((c) => (
              <tr key={c.id} data-testid={'competitor-' + c.key} class={c.status !== 'active' ? 'retired' : ''}>
                <td>{c.name} {c.status !== 'active' ? <small class="muted">({c.status})</small> : null}</td>
                <td>{c.bib}</td><td>{c.team}</td>
                {categories.map((cat) => <td key={cat.key}>{(c as unknown as Record<string, string>)[cat.field]}</td>)}
                <td class="muted">{entriesOf(c.id).join(', ')}</td>
                <td>
                  <Button onClick={() => setEditing(c)} testid={'edit-' + c.key}>{t('org.edit')}</Button>
                  {c.status === 'active' ? <Button onClick={() => setMerge({ from: c, into: '' })} testid={'merge-' + c.key}>{t('org.roster.merge')}</Button> : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      {adding || editing ? (
        <CompetitorForm competitor={editing} labels={m.labels} onClose={() => { setAdding(false); setEditing(null); }} />
      ) : null}
      {merge ? (
        <Confirm title={t('org.roster.merge.title', { name: merge.from.name })} text={t('org.roster.merge.text')} yes={t('org.roster.merge')} danger testid="merge-dialog"
          onNo={() => setMerge(null)}
          onYes={() => { if (!merge.into) return; const mm = merge; setMerge(null); void command('competitor.merge', mm.into, { into: mm.into, from: mm.from.id }); }}>
          <label class="field"><span>{t('org.roster.merge.into')}</span>
            <select value={merge.into} onChange={(e) => setMerge({ ...merge, into: (e.target as HTMLSelectElement).value })} data-testid="merge-into">
              <option value="">—</option>
              {competitors.filter((c) => c.id !== merge.from.id && c.status === 'active').map((c) => <option key={c.id} value={c.id}>{c.name}{c.bib ? ' #' + c.bib : ''}{c.team ? ' · ' + c.team : ''}</option>)}
            </select></label>
        </Confirm>
      ) : null}
    </div>
  );
}

function CompetitorForm(props: { competitor: Competitor | null; labels: Record<string, string[]>; onClose: () => void }) {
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
      const a = await command('competitor.create', id, { id, key: v.key || v.name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, ''), name: v.name, bib: v.bib, team: v.team, gender: v.gender, age_group: v.age_group, experience: v.experience, contact: v.contact, public_bib_only: publicBibOnly });
      if (a.accepted) props.onClose();
    }
  };
  const labelSelect = (cat: string, field: string) => (
    <label class="field" key={field}><span>{t('org.label.' + cat)}</span>
      <select value={v[field]} onChange={(e) => set(field, (e.target as HTMLSelectElement).value)} data-testid={'form-' + field}>
        <option value="">—</option>
        {(props.labels[cat] || []).map((l) => <option key={l} value={l}>{l}</option>)}
      </select></label>
  );
  return (
    <div class="modal" data-testid="competitor-form">
      <div class="dialog">
        <h2>{c ? t('org.roster.edit.title', { name: c.name }) : t('org.roster.add')}</h2>
        <div class="form-grid">
          <label class="field"><span>{t('org.roster.name')}</span><input type="text" value={v.name} onInput={(e) => set('name', (e.target as HTMLInputElement).value)} data-testid="form-name" /></label>
          <label class="field"><span>{t('org.roster.key')}</span><input type="text" value={v.key} onInput={(e) => set('key', (e.target as HTMLInputElement).value)} data-testid="form-key" placeholder={t('org.roster.key.auto')} /></label>
          <label class="field"><span>{t('org.roster.bib')}</span><input type="text" value={v.bib} onInput={(e) => set('bib', (e.target as HTMLInputElement).value)} data-testid="form-bib" /></label>
          <label class="field"><span>{t('org.roster.team')}</span><input type="text" value={v.team} onInput={(e) => set('team', (e.target as HTMLInputElement).value)} data-testid="form-team" /></label>
          {labelSelect('gender', 'gender')}{labelSelect('age_group', 'age_group')}{labelSelect('experience', 'experience')}
          <label class="field"><span>{t('org.roster.contact')}</span><input type="text" value={v.contact} onInput={(e) => set('contact', (e.target as HTMLInputElement).value)} data-testid="form-contact" /></label>
          <label><input type="checkbox" checked={publicBibOnly} onChange={(e) => setPublicBibOnly((e.target as HTMLInputElement).checked)} /> {t('org.roster.public_bib_only')}</label>
        </div>
        <div class="actions">
          <Button onClick={props.onClose}>{t('head.cancel')}</Button>
          <Button kind="primary" disabled={!v.name.trim()} onClick={() => void save()} testid="form-save">{t('org.setup.save')}</Button>
        </div>
      </div>
    </div>
  );
}
