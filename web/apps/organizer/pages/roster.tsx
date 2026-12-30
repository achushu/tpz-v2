// Competitors (39.1; 13.1): add, edit, merge, enter in an event and withdraw
// from one. A competitor is edited in a card under their row (20.22). Each
// event a competitor is entered in leads to its card on the events board,
// where the running order lives (20.14).
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button, Confirm, Field, Modal } from '../../../shared/ui';
import type { CompetitorRecord as Competitor, ManageEvent } from '../../../shared/orgtypes';
import { command, create, enter, entryKey, labelCategories, leave, newKey, offerUndo, send, state, takeBack, unsaved } from '../org';
import type { Step } from '../org';
import { outcome, SaveCard, useCard } from '../setting';
import type { Card, CardField } from '../setting';
import { CompetitorChoice } from '../choice';
import { EntryState, setEntryStatus, useGuarded } from '../entry';
import type { Guarded } from '../entry';

/** Whether a competitor has an entry in an event, withdrawn or not: each has one at most. */
const inEvent = (e: ManageEvent, id: string) => (e.entries || []).some((x) => x.competitor === id);

export function RosterPage() {
  const s = useStore(state);
  const m = s.manage!;
  const competitors = m.competitors || [];
  const [filter, setFilter] = useState('');
  // The competitor whose card is open; the card sits under their row.
  const [editing, setEditing] = useState('');
  const card = useCompetitorCard(competitors.find((c) => c.id === editing));
  const held = useStore(unsaved);
  const [guarded, guardDialog] = useGuarded();
  const [adding, setAdding] = useState(false);
  const [merge, setMerge] = useState<{ from: Competitor; into: string } | null>(null);
  const [leaving, setLeaving] = useState<Competitor | null>(null);
  const [showRetired, setShowRetired] = useState(false);
  // One with an unsaved card stays in the list whatever is searched for (20.19).
  const shown = competitors.filter((c) => held[cardID(c.id)] || ((showRetired || c.status === 'active') && (!filter || (c.name + ' ' + c.bib + ' ' + c.team).toLowerCase().includes(filter.toLowerCase()))));
  const events = (m.events || []).filter((e) => e.status === 'active');
  // The events of each competitor, from one pass over the entries.
  const entered = new Map<string, typeof events>();
  for (const e of events) for (const x of e.entries || []) if (x.status === 'active') entered.set(x.competitor, (entered.get(x.competitor) || []).concat(e));
  // Undone, the entries a merge moves go back: those in the events the other competitor has no entry in.
  const mergeInto = (from: Competitor, into: string) => {
    const entries = (m.events || []).filter((e) => !inEvent(e, into)).flatMap((e) => (e.entries || []).filter((x) => x.competitor === from.id).map((x) => x.id));
    void command('competitor.merge', into, { into, from: from.id }, { label: t('org.undo.merge', { name: from.name }), steps: [{ kind: 'competitor.unmerge', target: from.id, payload: { into, from: from.id, entries } }] });
  };
  // The entries a competitor has still to compete in: those of events in use whose result is not published.
  const remaining = (id: string) => events.flatMap((e) => (e.entries || []).filter((x) => x.competitor === id && x.status === 'active' && x.state !== 'published').map((x) => ({ ...x, name: e.name })));
  // Withdraws a competitor from all of them (13.5). The dialog has said which are on the floor; one
  // published since it opened keeps its result. It stops at a refusal, and the undo is for those withdrawn.
  const withdrawAll = async (c: Competitor) => {
    const steps: Step[] = [];
    for (const x of remaining(c.id)) {
      const payload = { id: x.id, status: 'withdrawn' };
      let a = await command('entry.update', x.id, payload);
      if (a.code === 'needs-confirmation' && a.field === 'confirm') a = await command('entry.update', x.id, { ...payload, confirm: 'confirmed' });
      if (a.accepted) steps.push({ kind: 'entry.update', target: x.id, payload: { id: x.id, status: 'active' } });
      else if (a.code !== 'needs-confirmation') break;
    }
    if (steps.length) offerUndo({ label: t('org.undo.withdraw', { name: c.name }), steps });
  };
  // Another competitor's card in place of the open one, or none.
  const select = (id: string) => leave([cardID(editing)], () => setEditing(id));
  const edit = (c: Competitor) => select(editing === c.id ? '' : c.id);
  return (
    <div class="page roster" data-testid="roster">
      <section class="card">
        <div class="row-fields">
          <h2>{t('org.roster.title')} <small class="muted">{shown.length}</small></h2>
          <input type="search" placeholder={t('org.roster.filter')} value={filter} onInput={(e) => setFilter(e.currentTarget.value)} data-testid="roster-filter" />
          <label><input type="checkbox" checked={showRetired} onChange={(e) => setShowRetired(e.currentTarget.checked)} /> {t('org.roster.retired')}</label>
          <Button kind="primary" onClick={() => setAdding(true)} testid="competitor-add">{t('org.roster.add')}</Button>
        </div>
        <table class="board" data-testid="competitors">
          <thead><tr><th>{t('org.roster.name')}</th><th>{t('org.roster.bib')}</th><th>{t('org.roster.team')}</th>{labelCategories.map((c) => <th key={c.key}>{t('org.label.' + c.field)}</th>)}<th>{t('org.roster.entries')}</th><th /></tr></thead>
          <tbody>
            {shown.map((c) => [
              <tr key={c.id} data-testid={'competitor-' + c.key} class={`clickable ${c.status !== 'active' ? 'retired' : ''} ${editing === c.id ? 'open' : ''}`}
                onClick={(ev) => { if (!(ev.target as Element).closest('a, button')) edit(c); }}>
                <td>{c.name} {c.status !== 'active' ? <small class="muted">({c.status})</small> : null}</td>
                <td>{c.bib}</td><td>{c.team}</td>
                {labelCategories.map((cat) => <td key={cat.key}>{c[cat.field]}</td>)}
                <td class="muted entered">
                  {(entered.get(c.id) || []).map((e, i) => [i ? ', ' : '', <a key={e.id} href={'#events/' + e.key} data-testid={'entered-' + e.key}>{e.name}</a>])}
                </td>
                <td>
                  <Button onClick={() => edit(c)} testid={'edit-' + c.key}>{t('org.edit')}</Button>
                </td>
              </tr>,
              editing === c.id ? (
                <tr key={c.id + '/detail'} class="competitor-detail-row"><td colSpan={5 + labelCategories.length}>
                  <CompetitorDetail competitor={c} card={card} labels={m.labels} events={events} guarded={guarded} onClose={() => select('')}
                    onMerge={c.status === 'active' ? () => leave([cardID(c.id)], () => setMerge({ from: c, into: '' })) : undefined}
                    onWithdraw={remaining(c.id).length ? () => setLeaving(c) : undefined} />
                </td></tr>
              ) : null,
            ])}
          </tbody>
        </table>
      </section>
      {adding ? <AddCompetitor labels={m.labels} events={events} onClose={() => setAdding(false)} /> : null}
      {merge ? (
        <Confirm title={t('org.roster.merge.title', { name: merge.from.name })} text={t('org.roster.merge.text')} yes={t('org.roster.merge')} danger testid="merge-dialog"
          onNo={() => setMerge(null)}
          onYes={() => { if (!merge.into) return; setMerge(null); setEditing(''); mergeInto(merge.from, merge.into); }}>
          <Field label={t('org.roster.merge.into')}>
            <CompetitorChoice competitors={competitors.filter((c) => c.id !== merge.from.id && c.status === 'active')} value={merge.into} onChange={(into) => setMerge({ ...merge, into })} placeholder="—" testid="merge-into" /></Field>
        </Confirm>
      ) : null}
      {leaving ? (
        <Confirm title={t('org.roster.withdraw.title', { name: leaving.name })} text={t('org.roster.withdraw.text')} yes={t('org.events.withdraw')} danger testid="withdraw-dialog"
          onNo={() => setLeaving(null)} onYes={() => { setLeaving(null); void withdrawAll(leaving); }}>
          <ul>{remaining(leaving.id).map((x) => <li key={x.id}>{x.name}{x.current ? <strong class="warn"> · {t('org.events.on_floor')}</strong> : null}</li>)}</ul>
        </Confirm>
      ) : null}
      {guardDialog}
    </div>
  );
}

const texts = ['key', 'name', 'bib', 'team', 'gender', 'age_group', 'experience', 'contact'] as const;
type Text = typeof texts[number];
type Values = Pick<Competitor, Text | 'public_bib_only'>;
type SetValue = <K extends keyof Values>(k: K, v: Values[K]) => void;

const fieldKeys = [...texts, 'public_bib_only'] as const;
const blank: Values = { key: '', name: '', bib: '', team: '', gender: '', age_group: '', experience: '', contact: '', public_bib_only: false };

const cardID = (id: string) => 'competitor:' + id;

/** The card of the competitor that is open (none while there is none), saved in one command (20.19). */
function useCompetitorCard(c: Competitor | undefined): Card {
  return useCard(c ? cardID(c.id) : '', c ? c.name : '', c ? Object.fromEntries(fieldKeys.map((k): [string, CardField] =>
    [k, { label: t((labelCategories.some((l) => l.field === k) ? 'org.label.' : 'org.roster.') + k), value: c[k], required: k === 'name' }])) : {}, async (changed, v) => {
    if (!c) return { saved: [] };
    const patch = (from: Record<string, unknown>) => ({ id: c.id, ...Object.fromEntries(changed.map((k) => [k, from[k]])) });
    return outcome(await send('competitor.update', c.id, patch(v), { label: t('org.undo.edit', { name: c.name }), steps: [{ kind: 'competitor.update', target: c.id, payload: patch(c as unknown as Record<string, unknown>) }] }), changed);
  });
}

/** The fields of a competitor, in the form of one added and in the card of one edited. */
function CompetitorFields(props: { values: Values; set: SetValue; labels: Record<string, string[]> }) {
  const { values: v, set } = props;
  const text = (k: Text, placeholder?: string) => <Field label={t('org.roster.' + k)}><input type="text" value={v[k]} onInput={(e) => set(k, e.currentTarget.value)} data-testid={'form-' + k} placeholder={placeholder} /></Field>;
  return (
    <div class="form-grid">
      {text('name')}
      {text('key', t('org.roster.key.auto'))}
      {text('bib')}
      {text('team')}
      {labelCategories.map(({ key: cat, field }) => (
        <Field key={field} label={t('org.label.' + field)}>
          <select value={v[field]} onChange={(e) => set(field, e.currentTarget.value)} data-testid={'form-' + field}>
            <option value="">—</option>
            {(props.labels[cat] || []).map((l) => <option key={l} value={l}>{l}</option>)}
          </select></Field>
      ))}
      {text('contact')}
      <label><input type="checkbox" checked={v.public_bib_only} onChange={(e) => set('public_bib_only', e.currentTarget.checked)} /> {t('org.roster.public_bib_only')}</label>
    </div>
  );
}

/** A competitor added, and entered in the events ticked, the whole undone as one change (13.9, 20.17). */
function AddCompetitor(props: { labels: Record<string, string[]>; events: ManageEvent[]; onClose: () => void }) {
  const [v, setV] = useState(blank);
  const [enterIn, setEnterIn] = useState<Set<string>>(new Set());
  const save = async () => {
    const key = v.key || newKey('competitors', v.name);
    const id = await create('competitor.create', { ...v, key });
    if (!id) return;
    // The entries go before the competitor, who is used while there is one.
    const steps = [takeBack('competitor', id)];
    for (const e of props.events.filter((o) => enterIn.has(o.id))) {
      const entry = await create('entry.create', { key: entryKey(e, { key }), event: e.id, competitor: id });
      if (!entry) break;
      steps.unshift(takeBack('entry', entry));
    }
    offerUndo({ label: t('org.undo.add', { name: v.name }), steps });
    props.onClose();
  };
  return (
    <Modal form onClose={props.onClose} testid="competitor-form">
      <h2>{t('org.roster.add')}</h2>
      <CompetitorFields values={v} set={(k, x) => setV((was) => ({ ...was, [k]: x }))} labels={props.labels} />
      {props.events.length ? <h3>{t('org.roster.enter')}</h3> : null}
      <div class="form-grid" data-testid="form-events">
        {props.events.map((e) => <label key={e.id} class="check"><input type="checkbox" checked={enterIn.has(e.id)} onChange={(ev) => { const next = new Set(enterIn); if (ev.currentTarget.checked) next.add(e.id); else next.delete(e.id); setEnterIn(next); }} data-testid={'form-enter-' + e.key} /> {e.name} <small class="muted">{e.ring_name}</small></label>)}
      </div>
      <div class="actions">
        <Button onClick={props.onClose}>{t('head.cancel')}</Button>
        <Button kind="primary" disabled={!v.name.trim()} onClick={() => void save()} testid="form-save">{t('org.setup.save')}</Button>
      </div>
    </Modal>
  );
}

/**
 * The card of a competitor, under their row: the fields, saved together, and
 * every event they are entered in, each withdrawn or reinstated by itself
 * (13.5). Another is entered as it is chosen. Merging the competitor into
 * another starts here too (13.1), in the card of the one that is to go, and so
 * does withdrawing one from every event still to come (13.5). One who is
 * retired is reinstated here, their withdrawn entries staying so (13.5).
 */
function CompetitorDetail(props: { competitor: Competitor; card: Card; labels: Record<string, string[]>; events: ManageEvent[]; guarded: Guarded; onClose: () => void; onMerge?: () => void; onWithdraw?: () => void }) {
  const { competitor: c, card } = props;
  const active = c.status === 'active';
  const reinstate = () => void command('competitor.update', c.id, { id: c.id, status: 'active' }, { label: t('org.undo.reinstate', { name: c.name }), steps: [{ kind: 'competitor.update', target: c.id, payload: { id: c.id, status: 'retired' } }] });
  const entries = props.events.flatMap((e) => (e.entries || []).filter((x) => x.competitor === c.id).map((x) => ({ e, x })));
  return (
    <SaveCard card={card} testid="competitor-form" class="competitor-detail" head={<>
      <span class="spacer" />
      {props.onMerge ? <Button onClick={props.onMerge} testid={'merge-' + c.key}>{t('org.roster.merge.open')}</Button> : <Button onClick={reinstate} testid={'reinstate-' + c.key}>{t('org.events.reinstate')}</Button>}
      <Button onClick={props.onClose}>{t('org.close')}</Button>
    </>}>
      <CompetitorFields values={Object.fromEntries(fieldKeys.map((k) => [k, card.value(k)])) as unknown as Values} set={card.set} labels={props.labels} />
      <div data-testid="form-entered">
        <h3>{t('org.roster.entries')} ({entries.filter(({ x }) => x.status === 'active').length})</h3>
        <table class="board" data-testid="entries">
          <tbody>
            {entries.map(({ e, x }) => (
              <tr key={x.id} data-testid={'entry-' + x.key} class={`${x.status !== 'active' ? 'retired' : ''} ${x.current ? 'current' : ''}`}>
                <td><a href={'#events/' + e.key}>{e.name}</a> {x.current ? <strong class="warn">· {t('org.events.on_floor')}</strong> : null}</td>
                <td class="muted">{e.ring_name}</td>
                <td class="muted"><EntryState entry={x} /></td>
                <td>{x.status === 'active' ? <Button onClick={() => setEntryStatus(props.guarded, x, 'withdrawn')} testid="entry-withdraw">{t('org.events.withdraw')}</Button>
                  : active ? <Button onClick={() => setEntryStatus(props.guarded, x, 'active')} testid="entry-reinstate">{t('org.events.reinstate')}</Button> : null}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <div class="row-fields">
          {active ? (
            <select value="" onChange={(ev) => { const e = props.events.find((o) => o.id === ev.currentTarget.value); if (e) void enter(e, c); }} data-testid={'enter-' + c.key} aria-label={t('org.roster.enter')}>
              <option value="">{t('org.roster.enter')}</option>
              {props.events.filter((e) => !inEvent(e, c.id)).map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
            </select>
          ) : null}
          <span class="spacer" />
          {props.onWithdraw ? <Button onClick={props.onWithdraw} testid={'withdraw-' + c.key}>{t('org.roster.withdraw.open')}</Button> : null}
        </div>
      </div>
    </SaveCard>
  );
}
