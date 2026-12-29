// Results (tasks 43–45a; Requirements 15, 24, 25): the standings with
// their tie-break diagnostics and manual tie resolution (15.2, 24.4), the
// all-around configuration (24.1, 24.6). What is public, and the relays'
// keys, are on the Settings page (25.1–25.5).
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button, Field, Modal } from '../../../shared/ui';
import { ExportBar, ResultsBody } from '../../../shared/results';
import type { AllAroundGroup, EventStandings, ResultsView, RoutineDetail, StandingDeductions } from '../../../shared/results';
import { api, command, labelCategories, pendingTies, saveSettings, state, token } from '../org';
import { figure, flag, outcome, SaveCard, Setting, useCard } from '../setting';
import type { CardField, Figure, Value } from '../setting';

async function loadDetail(entry: string): Promise<RoutineDetail | null> {
  const r = await api<RoutineDetail>('GET', '/api/results/routine/' + encodeURIComponent(entry));
  return r.ok ? r.data : null;
}

const tabs = ['standings', 'all-around'] as const;
type Tab = typeof tabs[number];

/**
 * `tab` is what the address names after the page (`#results/all-around`), so that
 * another page can lead to a tab and Back returns to the one before.
 */
export function ResultsPage(props: { tab?: string }) {
  const s = useStore(state);
  const data = s.results;
  const m = s.manage!;
  const settings = (m.competition && m.competition.settings) || {};
  const tab: Tab = (tabs as readonly string[]).includes(props.tab || '') ? props.tab as Tab : 'standings';
  const setTab = (x: Tab) => { location.hash = x === 'standings' ? 'results' : 'results/' + x; };
  // What counted against each result (15.8) is asked of the server, which
  // works it out per routine: once the standings show, and again whenever the
  // results view changes, which every publication, reopening and correction
  // does. An answer that a later change has overtaken is dropped.
  const [deductions, setDeductions] = useState<Record<string, StandingDeductions>>({});
  useEffect(() => {
    if (!data || tab !== 'standings') return;
    let current = true;
    // A request that fails leaves the codes already shown; the next change asks again.
    api<{ entries: Record<string, StandingDeductions> | null }>('GET', '/api/results/deductions').then((r) => {
      if (current && r.ok && r.data) setDeductions(r.data.entries || {});
    }, () => undefined);
    return () => { current = false; };
  }, [data, tab]);
  if (!data) return <p class="muted">{t('join.opening')}</p>;
  const events = (data.events || []).filter((e): e is EventStandings => !!e);
  // The ties left to resolve are counted on the tab that has them (20.15).
  const ties = pendingTies(data);
  const waiting: Record<Tab, number> = { standings: ties.events, 'all-around': ties.allAround };
  return (
    <div class="page results-page" data-testid="results-page">
      <div class="row-fields tabs">
        {tabs.map((x) => <Button key={x} kind={tab === x ? 'primary' : 'plain'} onClick={() => setTab(x)} testid={'results-tab-' + x}>{t('results.tab.' + x)}{waiting[x] ? ` (${waiting[x]})` : ''}</Button>)}
        <span class="spacer" />
        <ExportBar token={token()} events={events} allAround={!!data.all_around} detail />
        <a href="/results" target="_blank" rel="noopener" class="btn plain" data-testid="open-results-app">{t('results.open_app')}</a>
      </div>
      {tab === 'standings' ? (
        <ResultsBody data={{ ...data, all_around: null }} organizer loadDetail={loadDetail} deductions={deductions}
          detailTools={(entry) => <p class="small"><a href={'#audit/routine/' + entry} data-testid="to-audit">{t('org.results.to_audit')}</a></p>} eventTools={(es) => <TieTools scope={'event:' + es.event.id} pending={!!es.pending_tie} tied={tiedEntries(es)} resolutions={es.resolutions || []} />} />
      ) : null}
      {tab === 'all-around' ? <AllAroundTab data={data} settings={settings} events={events} /> : null}
    </div>
  );
}

type Tied = { id: string; label: string };

/** The standings tied on one rank, group by group, each named as `item` names it for the resolution form. */
function tiedGroups<T extends { rank?: number; tied?: boolean }>(ranked: T[] | null, item: (st: T) => Tied): Tied[][] {
  const groups: Tied[][] = [];
  let cur: Tied[] = [];
  let rank = -1;
  for (const st of ranked || []) {
    if (st.tied && st.rank === rank) cur.push(item(st));
    else { if (cur.length > 1) groups.push(cur); cur = st.tied ? [item(st)] : []; rank = st.rank || -1; }
  }
  if (cur.length > 1) groups.push(cur);
  return groups;
}

/** The entries of each tied group of an event (15.2). */
function tiedEntries(es: EventStandings): Tied[][] {
  return tiedGroups(es.ranked, (st) => ({ id: st.entry, label: st.competitor.name }));
}

/** The competitors of each tied group of an all-around group (24.4). */
function tiedCompetitors(g: AllAroundGroup): Tied[][] {
  return tiedGroups(g.ranked, (st) => ({ id: st.competitor.id, label: st.competitor.name }));
}

/** Manual tie resolution (15.2, 24.4): order the tied group, give a reason. */
function TieTools(props: { scope: string; pending: boolean; tied: { id: string; label: string }[][]; resolutions: { id: string; reason: string; applied: boolean; entries: string[] }[] }) {
  const [open, setOpen] = useState(false);
  const [order, setOrder] = useState<string[]>([]);
  const [reason, setReason] = useState('');
  const group = props.tied[0] || [];
  // The order chosen counts only for the competitors it was chosen for: a result published,
  // reopened or withdrawn meanwhile can tie others, as many as before.
  const ordered = order.length === group.length && group.every((x) => order.includes(x.id)) ? order : group.map((x) => x.id);
  const move = (i: number, d: number) => { const next = ordered.slice(); const j = i + d; if (j < 0 || j >= next.length) return; [next[i], next[j]] = [next[j], next[i]]; setOrder(next); };
  const save = async () => {
    const a = await command('tie.resolve', props.scope, { scope: props.scope, entries: ordered, reason }, undefined);
    if (a.accepted) { setOpen(false); setReason(''); setOrder([]); }
  };
  return (
    <span class="tie-tools">
      {props.resolutions.map((r) => (
        <span key={r.id} class={`mark manual ${r.applied ? '' : 'stale'}`} data-testid="resolution" title={r.reason}>
          {t(r.applied ? 'results.resolved' : 'results.resolved_stale')}: {r.reason}
          <Button onClick={() => void command('tie.resolve.remove', props.scope, { scope: props.scope, id: r.id })} testid="resolution-remove">×</Button>
        </span>
      ))}
      {props.pending && group.length ? <Button kind="primary" onClick={() => { setOrder([]); setOpen(!open); }} testid="resolve-tie">{t('results.resolve')}</Button> : null}
      {open && group.length ? (
        <Modal onClose={() => setOpen(false)} testid="resolve-dialog">
          <h3>{t('results.resolve.title')}</h3>
          <ol class="resolve-order">
            {ordered.map((id, i) => <li key={id} data-testid={'resolve-' + id}>{group.find((x) => x.id === id)!.label} <Button disabled={i === 0} onClick={() => move(i, -1)} testid="resolve-up">↑</Button><Button disabled={i === ordered.length - 1} onClick={() => move(i, 1)} testid="resolve-down">↓</Button></li>)}
          </ol>
          <Field label={t('results.resolve.reason')}><input type="text" value={reason} onInput={(e) => setReason(e.currentTarget.value)} data-testid="resolve-reason" /></Field>
          <div class="row-fields">
            <Button kind="primary" disabled={!reason.trim()} onClick={() => void save()} testid="resolve-save">{t('results.resolve.save')}</Button>
            <Button onClick={() => setOpen(false)}>{t('join.confirm.no')}</Button>
          </div>
        </Modal>
      ) : null}
    </span>
  );
}

/** The all-around: what counts for it (24.1, 24.6), saved together so that the standings are worked out once, and its standings. */
function AllAroundTab(props: { data: ResultsView; settings: Record<string, unknown>; events: EventStandings[] }) {
  const st = props.settings;
  const count = Number(st.all_around_count ?? 4);
  const groupBy = (st.all_around_group_by as string[] | undefined) ?? ['age-group', 'gender'];
  const ids = props.events.map((x) => x.event.id);
  const list = (v: Value): string[] => (v ? String(v).split(' ') : []);
  const one: Figure = { min: 1, whole: true };
  const card = useCard('all-around', t('results.all_around'), {
    all_around: flag(st, 'all_around', false, 'results.aa.enabled'),
    all_around_count: figure(st, 'all_around_count', 4, one, 'results.aa.count'),
    all_around_minimum: figure(st, 'all_around_minimum', count, one, 'results.aa.minimum'),
    ...Object.fromEntries(labelCategories.map(({ key, field }): [string, CardField] => ['by:' + key, { label: t('org.label.' + field), value: groupBy.includes(key) }])),
    // The events counted, in the order of the page; none is no list, which counts them all.
    events: { label: t('results.aa.events'), value: inOrder((st.all_around_events as string[] | undefined) || []),
      show: (v) => (v ? props.events.filter((x) => list(v).includes(x.event.id)).map((x) => x.event.name).join(', ') : t('results.aa.events_all')) },
  }, async (changed, v) => {
    const patch: Record<string, unknown> = {};
    for (const key of changed) {
      if (key === 'all_around') patch.all_around = v[key];
      else if (key.startsWith('by:')) patch.all_around_group_by = groupBy.concat(labelCategories.map((c) => c.key).filter((c) => !groupBy.includes(c))).filter((c) => v['by:' + c]);
      else if (key === 'events') patch.all_around_events = v.events ? list(v.events) : null;
      else patch[key] = Number(v[key]);
    }
    // Not set, the least to qualify follows the number counted: the one on the page is kept.
    if ('all_around_count' in patch && st.all_around_minimum === undefined) patch.all_around_minimum = Number(v.all_around_minimum);
    return outcome(await saveSettings(patch), changed);
  });
  function inOrder(chosen: string[]): string { return ids.filter((id) => chosen.includes(id)).concat(chosen.filter((id) => !ids.includes(id))).join(' '); }
  const listed = list(card.value('events'));
  // No list counts every event, so the last one ticked cannot be unticked: an empty list would count them all.
  const counted = ids.filter((id) => !listed.length || listed.includes(id));
  return (
    <div class="page">
      <SaveCard card={card} testid="aa-config">
        <Setting card={card} name="all_around" testid="aa-enabled" />
        <div class="row-fields">
          <Setting card={card} name="all_around_count" testid="aa-count" inline />
          <Setting card={card} name="all_around_minimum" testid="aa-minimum" inline />
        </div>
        <div class="row-fields">
          <span>{t('results.aa.group_by')}:</span>
          {labelCategories.map(({ key }) => <Setting key={key} card={card} name={'by:' + key} testid={'aa-group-' + key} />)}
        </div>
        <div class="row-fields">
          <span>{t('results.aa.events')}:</span>
          <label><input type="checkbox" checked={!listed.length} onChange={(e) => card.set('events', e.currentTarget.checked ? '' : inOrder(ids))} data-testid="aa-events-all" /> {t('results.aa.events_all')}</label>
          {props.events.map((es) => <label key={es.event.id}><input type="checkbox" checked={counted.includes(es.event.id)} disabled={counted.length === 1 && counted[0] === es.event.id} onChange={(e) => card.set('events', inOrder(e.currentTarget.checked ? counted.concat(es.event.id) : counted.filter((x) => x !== es.event.id)))} data-testid={'aa-event-' + es.key} /> {es.event.name}</label>)}
          {counted.length === 1 ? <span class="muted small" data-testid="aa-events-one">{t('results.aa.events_one')}</span> : null}
        </div>
      </SaveCard>
      {props.data.all_around ? <ResultsBody data={{ ...props.data, rings: [], recent: [] }} organizer groupTools={(g) => <TieTools scope={'all-around:' + g.key} pending={!!g.pending_tie} tied={tiedCompetitors(g)} resolutions={g.resolutions || []} />} /> : <p class="muted">{t('results.aa.off')}</p>}
    </div>
  );
}
