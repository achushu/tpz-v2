// The timing page (task 42a; Requirement 26): per ring, when the floor
// finishes, when each remaining entry and upcoming event starts and when the
// ring finishes, each with its basis and sample count; breaks; statistics
// with breakdowns; exclusions; CSV export. Organizer-only (26.11).
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button } from '../../../shared/ui';
import type { TimingPage as Page, TimingStats } from '../../../shared/orgtypes';
import { api, command, download, state } from '../org';

function secs(ns: number): string {
  const s = ns / 1e9;
  if (s >= 120) return `${Math.floor(s / 60)}m ${Math.round(s % 60)}s`;
  return s.toFixed(0) + ' s';
}
function clock(iso: string): string { return new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }); }

export function TimingPage() {
  const s = useStore(state);
  const [page, setPage] = useState<Page | null>(null);
  const [group, setGroup] = useState('overall');
  const [brk, setBrk] = useState({ ring: '', label: 'Lunch', from: '', minutes: 45 });
  const load = async () => { const r = await api<Page>('GET', '/api/timing'); if (r.ok) setPage(r.data); };
  // Estimates update live: on every change the ops view reports (26.6) and every half minute.
  useEffect(() => { void load(); }, [s.ops && s.ops.rings ? JSON.stringify(s.ops.rings.map((r) => [r.published, r.current])) : '', s.manage ? (s.manage.rings || []).map((r) => (r.breaks || []).length).join() : '']);
  useEffect(() => { const id = window.setInterval(() => void load(), 30000); return () => window.clearInterval(id); }, []);
  const rings = (s.manage && s.manage.rings || []).filter((r) => r.status === 'active');
  if (!page) return <p class="muted">…</p>;
  const groups = Array.from(new Set((page.statistics || []).map((x) => x.group)));
  const stats = (page.statistics || []).filter((x) => x.group === group);
  const addBreak = () => {
    if (!brk.ring || !brk.from) return;
    void command('ring.break', brk.ring, { ring: brk.ring, label: brk.label, from: new Date(brk.from).toISOString(), for: brk.minutes * 60e9 });
  };
  return (
    <div class="page timing" data-testid="timing">
      {(page.estimates || []).map((e) => (
        <section class="card" key={e.ring} data-testid={'timing-ring-' + e.ring}>
          <div class="row-fields">
            <h2>{e.ring_name}</h2>
            {e.floor_finish ? <span>{t('org.timing.floor_finish')}: <strong>{clock(e.floor_finish)}</strong></span> : null}
            {e.finish ? <span>{t('org.timing.ring_finish')}: <strong data-testid="ring-finish">{clock(e.finish)}</strong></span> : <span class="muted">{t('org.timing.nothing_left')}</span>}
          </div>
          <div class="timing-cols">
            <div>
              <h3>{t('org.timing.entries')}</h3>
              <table class="board small"><tbody>
                {(e.entries || []).map((x) => <tr key={x.entry} class={x.changeover ? 'changeover' : ''}><td>{clock(x.start)}</td><td>{x.competitor}{x.paired ? ' (' + t('org.ops.pair') + ')' : ''}</td><td class="muted">{x.event_name}</td><td class="muted small">{x.basis} · {t('org.timing.samples', { n: x.samples })}</td></tr>)}
              </tbody></table>
            </div>
            <div>
              <h3>{t('org.timing.events')}</h3>
              <table class="board small"><tbody>
                {(e.events || []).map((x) => <tr key={x.event}><td>{clock(x.start)}</td><td>{x.event_name}</td><td class="muted small">{x.basis} · {t('org.timing.samples', { n: x.samples })}</td></tr>)}
              </tbody></table>
              <h3>{t('org.timing.breaks')}</h3>
              <ul>{(e.breaks || []).map((b) => <li key={b.id}>{b.label} {clock(b.from)} · {secs(b.for)} <Button onClick={() => void command('ring.break.remove', e.ring, { ring: e.ring, id: b.id })} testid="break-remove">{t('org.rings.release')}</Button></li>)}</ul>
            </div>
          </div>
        </section>
      ))}
      <section class="card">
        <h3>{t('org.timing.add_break')}</h3>
        <div class="row-fields">
          <select value={brk.ring} onChange={(e) => setBrk({ ...brk, ring: (e.target as HTMLSelectElement).value })} data-testid="break-ring"><option value="">{t('join.ring')}</option>{rings.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}</select>
          <input type="text" value={brk.label} onInput={(e) => setBrk({ ...brk, label: (e.target as HTMLInputElement).value })} data-testid="break-label" />
          <input type="datetime-local" value={brk.from} onInput={(e) => setBrk({ ...brk, from: (e.target as HTMLInputElement).value })} data-testid="break-from" />
          <input type="number" value={brk.minutes} min={1} onInput={(e) => setBrk({ ...brk, minutes: Number((e.target as HTMLInputElement).value) })} data-testid="break-minutes" /> min
          <Button kind="primary" disabled={!brk.ring || !brk.from} onClick={addBreak} testid="break-add">{t('org.timing.add_break')}</Button>
        </div>
      </section>
      <section class="card" data-testid="timing-stats">
        <div class="row-fields">
          <h2>{t('org.timing.statistics')}</h2>
          <select value={group} onChange={(e) => setGroup((e.target as HTMLSelectElement).value)} data-testid="stats-group">{groups.map((g) => <option key={g} value={g}>{t('org.timing.group.' + g)}</option>)}</select>
          <span class="muted">{t('org.timing.excluded', { n: page.excluded })} · {t('org.timing.defaults', { cycle: secs(page.default_cycle), outlier: secs(page.outlier) })}</span>
          <span class="spacer" />
          <Button onClick={() => void download('/api/timing.csv', 'timing-routines.csv')} testid="timing-csv">{t('org.timing.csv.routines')}</Button>
          <Button onClick={() => void download('/api/timing.csv?per=summary', 'timing-summary.csv')} testid="timing-csv-summary">{t('org.timing.csv.summary')}</Button>
        </div>
        <table class="board">
          <thead><tr><th>{t('org.timing.key')}</th><th>n</th><th>{t('org.timing.mean')}</th><th>{t('org.timing.median')}</th><th>min</th><th>max</th><th>{t('org.timing.spread')}</th><th>{t('org.timing.timed')}</th><th>{t('org.timing.duration')}</th><th>{t('org.timing.remainder')}</th></tr></thead>
          <tbody>{stats.map((x: TimingStats) => <tr key={x.key}><td>{x.key}</td><td>{x.count}</td><td>{secs(x.mean)}</td><td>{secs(x.median)}</td><td>{secs(x.min)}</td><td>{secs(x.max)}</td><td>{secs(x.spread)}</td><td>{x.timed}</td><td>{x.timed ? secs(x.mean_duration) : ''}</td><td>{x.timed ? secs(x.mean_remainder) : ''}</td></tr>)}</tbody>
        </table>
        <h3>{t('org.timing.measurements')} ({(page.measurements || []).length})</h3>
        <table class="board small">
          <thead><tr><th>{t('org.ops.time')}</th><th>{t('join.ring')}</th><th>{t('shell.event')}</th><th>{t('shell.competitor')}</th><th>{t('org.timing.cycle')}</th><th>{t('org.timing.duration')}</th><th />
          </tr></thead>
          <tbody>{(page.measurements || []).map((x) => <tr key={x.entry} class={x.excluded ? 'excluded' : ''}><td>{clock(x.published)}</td><td>{x.ring_name}</td><td>{x.event_name}{x.changeover ? ' ↳' : ''}</td><td>{x.competitor}{x.paired ? ' (' + t('org.ops.pair') + ')' : ''}</td><td>{x.no_cycle ? '—' : secs(x.cycle)}</td><td>{x.duration ? secs(x.duration) : ''}</td><td class="muted">{x.excluded ? t('org.timing.excluded_as', { why: x.excluded }) : ''}</td></tr>)}</tbody>
        </table>
      </section>
    </div>
  );
}
