// Results (tasks 43–45a; Requirements 15, 24, 25): the standings with
// their tie-break diagnostics and manual tie resolution (15.2, 24.4), the
// all-around configuration (24.1, 24.6), public results and the public
// feed's settings, relay keys and the relays' records (25.1–25.5, 25.14).
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useDraft, useStore } from '../../../shared/store';
import { Button, Modal } from '../../../shared/ui';
import { ExportBar, ResultsBody } from '../../../shared/results';
import type { AllAroundGroup, EventStandings, ResultsView, RoutineDetail, StandingDeductions } from '../../../shared/results';
import type { RelayStatus } from '../../../shared/orgtypes';
import { api, command, labelCategories, pendingTies, saveSettings, showError, state, token } from '../org';
import { numberFrom } from '../setting';
import { RelayList } from '../relays';

const nameFormats = ['full', 'first-initial', 'bib'];

async function loadDetail(entry: string): Promise<RoutineDetail | null> {
  const r = await api<RoutineDetail>('GET', '/api/results/routine/' + encodeURIComponent(entry));
  return r.ok ? r.data : null;
}

const tabs = ['standings', 'all-around', 'public'] as const;
type Tab = typeof tabs[number];

/**
 * `tab` is what the address names after the page (`#results/public`), so that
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
  const setSetting = (patch: Record<string, unknown>) => void saveSettings(patch);
  // The ties left to resolve are counted on the tab that has them (20.15).
  const ties = pendingTies(data);
  const waiting: Record<Tab, number> = { standings: ties.events, 'all-around': ties.allAround, public: 0 };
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
      {tab === 'all-around' ? <AllAroundTab data={data} settings={settings} events={events} setSetting={setSetting} /> : null}
      {tab === 'public' ? <PublicTab data={data} settings={settings} setSetting={setSetting} relays={(s.ops && s.ops.relays) || []} /> : null}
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
          <label class="field"><span>{t('results.resolve.reason')}</span><input type="text" value={reason} onInput={(e) => setReason((e.target as HTMLInputElement).value)} data-testid="resolve-reason" /></label>
          <div class="row-fields">
            <Button kind="primary" disabled={!reason.trim()} onClick={() => void save()} testid="resolve-save">{t('results.resolve.save')}</Button>
            <Button onClick={() => setOpen(false)}>{t('join.confirm.no')}</Button>
          </div>
        </Modal>
      ) : null}
    </span>
  );
}

function AllAroundTab(props: { data: ResultsView; settings: Record<string, unknown>; events: EventStandings[]; setSetting: (p: Record<string, unknown>) => void }) {
  const st = props.settings;
  const enabled = st.all_around === true;
  const count = Number(st.all_around_count ?? 4);
  const minimum = Number(st.all_around_minimum ?? count);
  const groupBy = (st.all_around_group_by as string[] | undefined) ?? ['age-group', 'gender'];
  const listed = (st.all_around_events as string[] | undefined) ?? [];
  // No list counts every event, so the last one ticked cannot be unticked: an empty list would count them all.
  const counted = props.events.map((x) => x.event.id).filter((id) => !listed.length || listed.includes(id));
  const [c, setC] = useDraft(String(count));
  const [mn, setMn] = useDraft(String(minimum));
  return (
    <div class="page">
      <section class="card" data-testid="aa-config">
        <h2>{t('results.all_around')}</h2>
        <div class="row-fields">
          <label><input type="checkbox" checked={enabled} onChange={(e) => props.setSetting({ all_around: (e.target as HTMLInputElement).checked })} data-testid="aa-enabled" /> {t('results.aa.enabled')}</label>
          <label class="field inline"><span>{t('results.aa.count')}</span><input type="number" min={1} value={c} onInput={(e) => setC((e.target as HTMLInputElement).value)} data-testid="aa-count" /></label>
          <label class="field inline"><span>{t('results.aa.minimum')}</span><input type="number" min={1} value={mn} onInput={(e) => setMn((e.target as HTMLInputElement).value)} data-testid="aa-minimum" /></label>
          <Button disabled={(c === String(count) && mn === String(minimum)) || !numberFrom(c, 1) || !numberFrom(mn, 1)} onClick={() => props.setSetting({ all_around_count: Number(c), all_around_minimum: Number(mn) })} testid="aa-save">{t('org.setup.save')}</Button>
        </div>
        <div class="row-fields">
          <span>{t('results.aa.group_by')}:</span>
          {labelCategories.map(({ key: cat, field }) => <label key={cat}><input type="checkbox" checked={groupBy.includes(cat)} onChange={(e) => { const on = (e.target as HTMLInputElement).checked; props.setSetting({ all_around_group_by: on ? groupBy.concat(cat) : groupBy.filter((x) => x !== cat) }); }} data-testid={'aa-group-' + cat} /> {t('org.label.' + field)}</label>)}
        </div>
        <div class="row-fields">
          <span>{t('results.aa.events')}:</span>
          <label><input type="checkbox" checked={!listed.length} onChange={(e) => { if ((e.target as HTMLInputElement).checked) props.setSetting({ all_around_events: null }); }} data-testid="aa-events-all" /> {t('results.aa.events_all')}</label>
          {props.events.map((es) => <label key={es.event.id}><input type="checkbox" checked={counted.includes(es.event.id)} disabled={counted.length === 1 && counted[0] === es.event.id} onChange={(e) => { const on = (e.target as HTMLInputElement).checked; props.setSetting({ all_around_events: on ? counted.concat(es.event.id) : counted.filter((x) => x !== es.event.id) }); }} data-testid={'aa-event-' + es.key} /> {es.event.name}</label>)}
          {counted.length === 1 ? <span class="muted small" data-testid="aa-events-one">{t('results.aa.events_one')}</span> : null}
        </div>
      </section>
      {props.data.all_around ? <ResultsBody data={{ ...props.data, rings: [], recent: [] }} organizer groupTools={(g) => <TieTools scope={'all-around:' + g.key} pending={!!g.pending_tie} tied={tiedCompetitors(g)} resolutions={g.resolutions || []} />} /> : <p class="muted">{t('results.aa.off')}</p>}
    </div>
  );
}

function PublicTab(props: { data: ResultsView; settings: Record<string, unknown>; setSetting: (p: Record<string, unknown>) => void; relays: RelayStatus[] }) {
  const st = props.settings;
  const [name, setName] = useState('');
  const [issued, setIssued] = useState<{ name: string; key: string } | null>(null);
  // The relays are the operations view's, which the server keeps current: a key issued or revoked
  // shows at once, and each relay's last fetch as it goes on.
  const issue = async () => {
    const r = await api<{ name: string; key: string; error?: string }>('POST', '/api/feed/keys', { name });
    if (r.ok) { setIssued(r.data); setName(''); } else showError(r.data.error || '');
  };
  const revoke = async (id: string) => {
    const r = await api<{ error?: string }>('POST', '/api/feed/keys/' + id + '/revoke');
    if (!r.ok) showError(r.data.error || '');
  };
  return (
    <div class="page">
      <section class="card" data-testid="public-settings">
        <h2>{t('results.public')}</h2>
        <div class="row-fields">
          <label><input type="checkbox" checked={st.public_results === true} onChange={(e) => props.setSetting({ public_results: (e.target as HTMLInputElement).checked })} data-testid="public-results" /> {t('results.public.results')}</label>
          <span class="muted small">{t('results.public.results.text')}</span>
        </div>
        <div class="row-fields">
          <label><input type="checkbox" checked={st.public_feed === true} onChange={(e) => props.setSetting({ public_feed: (e.target as HTMLInputElement).checked })} data-testid="public-feed" /> {t('results.public.feed')}</label>
          <span class="muted small">{t('results.public.feed.text')}</span>
        </div>
        <div class="row-fields">
          <label class="field inline"><span>{t('results.public.names')}</span>
            <select value={String(st.public_name_format || 'full')} onChange={(e) => props.setSetting({ public_name_format: (e.target as HTMLSelectElement).value })} data-testid="public-names">{nameFormats.map((f) => <option key={f} value={f}>{t('results.public.names.' + f)}</option>)}</select></label>
          <label><input type="checkbox" checked={st.public_show_inputs === true} onChange={(e) => props.setSetting({ public_show_inputs: (e.target as HTMLInputElement).checked })} data-testid="public-inputs" /> {t('results.public.inputs')}</label>
        </div>
        <p class="muted small">{t('results.public.bib_only')}</p>
      </section>
      <section class="card" data-testid="relay-keys">
        <h2>{t('results.relays')}</h2>
        <p class="muted small">{t('results.relays.text')}</p>
        <div class="row-fields">
          <input type="text" placeholder={t('results.relays.name')} value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} data-testid="key-name" />
          <Button kind="primary" disabled={!name.trim()} onClick={() => void issue()} testid="key-issue">{t('results.relays.issue')}</Button>
        </div>
        {issued ? <p class="issued" data-testid="key-issued">{t('results.relays.issued', { name: issued.name })} <code data-testid="key-value">{issued.key}</code></p> : null}
        <RelayList relays={props.relays} onRevoke={(id) => void revoke(id)} testid={(id) => 'relay-' + id} />
      </section>
    </div>
  );
}
