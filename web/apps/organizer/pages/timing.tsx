// The timing page (task 42a; Requirement 26): the two settings the estimates
// rest on, the default cycle time and the outlier threshold; the statistics
// of cycle time with their breakdowns; the measurements and exclusions; CSV
// export. The estimates themselves — when each ring's floor and the ring
// finish, each entry's and event's start, the breaks — are on the ring's
// card of the operations view. Organizer-only (26.11).
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button } from '../../../shared/ui';
import type { TimingStats } from '../../../shared/orgtypes';
import { download, saveSettings, state } from '../org';
import { Setting } from '../setting';
import { clock, secs, useTiming } from '../timingdata';

export function TimingPage() {
  const s = useStore(state);
  const page = useTiming();
  const [group, setGroup] = useState('overall');
  const settings = (s.manage && s.manage.competition && s.manage.competition.settings) || {};
  if (!page) return <p class="muted">…</p>;
  const groups = Array.from(new Set((page.statistics || []).map((x) => x.group)));
  const stats = (page.statistics || []).filter((x) => x.group === group);
  return (
    <div class="page timing" data-testid="timing">
      <p class="muted" data-testid="timing-elsewhere">{t('org.timing.elsewhere')} <a href="#ops">{t('org.nav.ops')}</a></p>
      {s.manage && s.manage.competition ? (
        <section class="card" data-testid="timing-settings">
          <h3>{t('org.timing.settings')}</h3>
          <p class="muted">{t('org.timing.settings.text')}</p>
          <Setting label={t('org.setting.default_cycle_seconds')} value={String(settings.default_cycle_seconds ?? 150)} kind="number" min={1} onSave={(v) => void saveSettings({ default_cycle_seconds: Number(v) })} testid="setting-cycle" />
          <Setting label={t('org.setting.timing_outlier_seconds')} value={String(settings.timing_outlier_seconds ?? 900)} kind="number" min={1} onSave={(v) => void saveSettings({ timing_outlier_seconds: Number(v) })} testid="setting-outlier" />
        </section>
      ) : null}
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
