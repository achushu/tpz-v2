// The audit trail (task 42; 18.1–18.3): the log for a routine, event, ring
// or seat, exported as CSV, and how a published result was calculated from
// the inputs as they stood.
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button } from '../../../shared/ui';
import type { AuditEntry } from '../../../shared/orgtypes';
import { api, download, state } from '../org';

export function AuditPage() {
  const s = useStore(state);
  const m = s.manage!;
  const [kind, setKind] = useState<'routine' | 'event' | 'ring' | 'seat'>('event');
  const [id, setID] = useState('');
  const [entries, setEntries] = useState<AuditEntry[] | null>(null);
  const [replay, setReplay] = useState<{ result: { value: string; explanation: string[]; components: Record<string, string>; seq: number; published: string }; inputs: AuditEntry[]; published_seq: number } | null>(null);
  const [expanded, setExpanded] = useState<number | null>(null);
  const query = () => kind + '=' + encodeURIComponent(id);
  const load = async () => {
    const r = await api<{ entries: AuditEntry[] }>('GET', '/api/audit?' + query());
    if (r.ok) setEntries(r.data.entries || []);
  };
  const loadReplay = async (entry: string, seq: number) => {
    const r = await api<{ result: { value: string; explanation: string[]; components: Record<string, string>; seq: number; published: string }; inputs: AuditEntry[]; published_seq: number }>('GET', `/api/audit/result/${entry}/${seq}`);
    if (r.ok) setReplay(r.data);
  };
  const options = kind === 'ring' ? (m.rings || []).map((r) => ({ id: r.id, label: r.name }))
    : kind === 'event' ? (m.events || []).map((e) => ({ id: e.id, label: e.name }))
    : kind === 'routine' ? (m.events || []).flatMap((e) => (e.entries || []).map((x) => ({ id: x.id, label: `${e.name} · ${x.competitor_record.name}` })))
    : (m.rings || []).flatMap((r) => (r.seats || []).map((x) => ({ id: x.id, label: `${r.name} · ${x.kind === 'judge' ? t('org.seat.judge', { n: x.number || 0 }) : x.kind}` })));
  const publishes = (entries || []).filter((e) => e.kind === 'publish');
  return (
    <div class="page audit" data-testid="audit">
      <section class="card">
        <div class="row-fields">
          <h2>{t('org.audit.title')}</h2>
          <select value={kind} onChange={(e) => { setKind((e.target as HTMLSelectElement).value as typeof kind); setID(''); setEntries(null); }} data-testid="audit-kind">
            {(['routine', 'event', 'ring', 'seat'] as const).map((k) => <option key={k} value={k}>{t('org.audit.' + k)}</option>)}
          </select>
          <select value={id} onChange={(e) => setID((e.target as HTMLSelectElement).value)} data-testid="audit-id">
            <option value="">—</option>{options.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
          </select>
          <Button kind="primary" disabled={!id} onClick={() => void load()} testid="audit-load">{t('org.audit.show')}</Button>
          <Button disabled={!id} onClick={() => void download('/api/audit?' + query() + '&format=csv', 'audit.csv')} testid="audit-csv">{t('org.audit.csv')}</Button>
        </div>
        {entries ? (
          <table class="board audit-table" data-testid="audit-entries">
            <thead><tr><th>#</th><th>{t('org.ops.time')}</th><th>{t('org.audit.actor')}</th><th>{t('org.rings.device')}</th><th>{t('org.audit.command')}</th><th>{t('org.audit.payload')}</th></tr></thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.seq} data-testid={'audit-' + e.kind}>
                  <td>{e.seq}</td><td>{new Date(e.wall).toLocaleString()}</td><td>{e.actor.Kind} {e.actor.ID}</td><td class="muted small">{(e.device || '').slice(0, 8)}</td><td>{e.kind}</td>
                  <td class="payload"><Button onClick={() => setExpanded(expanded === e.seq ? null : e.seq)}>{expanded === e.seq ? t('org.audit.less') : t('org.audit.more')}</Button>
                    {expanded === e.seq ? <pre>{JSON.stringify(e.payload, null, 1)}</pre> : <span class="muted">{summarise(e)}</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : null}
        {entries && entries.length === 0 ? <p class="muted">{t('org.audit.none')}</p> : null}
      </section>
      {publishes.length ? (
        <section class="card" data-testid="replays">
          <h2>{t('org.audit.replay')}</h2>
          <div class="row-fields">
            {publishes.map((p) => {
              const pl = p.payload as { entry: string; record?: { seq: number; value: string } };
              return pl.record ? <Button key={p.seq} onClick={() => void loadReplay(pl.entry, pl.record!.seq)} testid={'replay-' + p.seq}>#{p.seq} · {pl.record.value}</Button> : null;
            })}
          </div>
          {replay ? (
            <div data-testid="replay">
              <p><strong>{replay.result.value}</strong> <span class="muted">{Object.keys(replay.result.components || {}).map((k) => `${k}: ${replay.result.components[k]}`).join(' · ')}</span></p>
              <pre class="explain">{(replay.result.explanation || []).join('\n')}</pre>
              <h3>{t('org.audit.inputs_at_publish')}</h3>
              <table class="board"><tbody>{replay.inputs.map((e) => <tr key={e.seq}><td>{e.seq}</td><td>{e.actor.Kind} {e.actor.ID}</td><td>{e.kind}</td><td class="muted">{summarise(e)}</td></tr>)}</tbody></table>
            </div>
          ) : null}
        </section>
      ) : null}
    </div>
  );
}

function summarise(e: AuditEntry): string {
  const p = (e.payload || {}) as Record<string, unknown>;
  const parts: string[] = [];
  for (const k of ['value', 'code', 'mark', 'reason', 'result', 'status', 'name', 'seat', 'device', 'to', 'mode']) if (p[k] !== undefined && typeof p[k] !== 'object') parts.push(`${k}: ${String(p[k])}`);
  if (p.move && typeof p.move === 'object') parts.push('to: ' + String((p.move as { to: string }).to));
  return parts.join(' · ');
}
