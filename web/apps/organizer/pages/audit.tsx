// The audit trail (task 42; 18.1–18.3): the log for a routine, event, ring
// or seat, exported as CSV, and how a published result was calculated from
// the inputs as they stood. What is chosen is in the address
// (`#audit/routine/<entry>`), so that a standings row can lead to its trail
// (20.14), and the trail is shown as soon as it is chosen (20.18).
import { useEffect, useRef, useState } from 'preact/hooks';
import { t, textOr } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button, seatLabel } from '../../../shared/ui';
import type { AuditEntry } from '../../../shared/orgtypes';
import { api, competitorName, download, showError, state } from '../org';

interface Published { seq: number; value: string }

const kinds = ['routine', 'event', 'ring', 'seat'] as const;
type Kind = typeof kinds[number];

/** `part` is what the address names after the page: the kind of record, then its identifier. */
export function AuditPage(props: { part?: string }) {
  const s = useStore(state);
  const m = s.manage!;
  const part = props.part || '';
  const cut = part.indexOf('/');
  const named = cut < 0 ? part : part.slice(0, cut);
  const kind: Kind = (kinds as readonly string[]).includes(named) ? named as Kind : 'event';
  const id = cut < 0 ? '' : part.slice(cut + 1);
  const [entries, setEntries] = useState<AuditEntry[] | null>(null);
  const [replay, setReplay] = useState<{ result: { value: string; explanation: string[]; components: Record<string, string>; seq: number; published: string }; inputs: AuditEntry[]; published_seq: number } | null>(null);
  const [expanded, setExpanded] = useState<number | null>(null);
  const query = () => kind + '=' + encodeURIComponent(id);
  // What is shown belongs to what is chosen: another choice clears it, and an answer still on its
  // way for the choice before is left out.
  const asked = useRef('');
  const choose = (k: Kind, to: string) => { location.hash = 'audit/' + k + (to ? '/' + to : ''); };
  useEffect(() => {
    asked.current = ''; setEntries(null); setReplay(null); setExpanded(null);
    if (id) void load();
  }, [kind, id]);
  const load = async () => {
    const q = asked.current = query();
    setReplay(null);
    const r = await api<{ entries: AuditEntry[]; error?: string }>('GET', '/api/audit?' + q);
    if (asked.current !== q) return;
    if (r.ok) setEntries(r.data.entries || []); else showError(r.data.error || '');
  };
  const loadReplay = async (entry: string, seq: number) => {
    const q = asked.current;
    const r = await api<{ result: { value: string; explanation: string[]; components: Record<string, string>; seq: number; published: string }; inputs: AuditEntry[]; published_seq: number; error?: string }>('GET', `/api/audit/result/${entry}/${seq}`);
    if (asked.current !== q) return;
    if (r.ok) setReplay(r.data); else showError(r.data.error || '');
  };
  // The records of the kind. Routines stand under their events and seats under their rings, so
  // that neither is one list of everything.
  type Choice = { id: string; label: string };
  const flat: Choice[] = kind === 'ring' ? (m.rings || []).map((r) => ({ id: r.id, label: r.name }))
    : kind === 'event' ? (m.events || []).map((e) => ({ id: e.id, label: e.name })) : [];
  const grouped: { label: string; options: Choice[] }[] = kind === 'routine' ? (m.events || []).map((e) => ({ label: e.name, options: (e.entries || []).map((x) => ({ id: x.id, label: competitorName(x) })) }))
    : kind === 'seat' ? (m.rings || []).map((r) => ({ label: r.name, options: (r.seats || []).map((x) => ({ id: x.id, label: seatLabel(x) })) })) : [];
  // The results these entries published, of the routines chosen: a pair published together is one
  // command with a result for each (23.7).
  const chosen = kind === 'routine' ? [id] : kind === 'event' ? ((m.events || []).find((e) => e.id === id)?.entries || []).map((x) => x.id) : null;
  const names: Record<string, string> = {};
  for (const e of m.events || []) for (const x of e.entries || []) names[x.id] = competitorName(x);
  const publishes = (entries || []).filter((e) => e.kind === 'publish').flatMap((e) => {
    const p = e.payload as { entry: string; record?: Published; both?: { entry: string }; both_record?: Published };
    return [{ log: e.seq, entry: p.entry, record: p.record }, { log: e.seq, entry: p.both ? p.both.entry : '', record: p.both_record }];
  }).filter((p) => p.record && (!chosen || chosen.includes(p.entry)));
  return (
    <div class="page audit" data-testid="audit">
      <section class="card">
        <div class="row-fields">
          <h2>{t('org.audit.title')}</h2>
          <select value={kind} onChange={(e) => choose((e.target as HTMLSelectElement).value as Kind, '')} data-testid="audit-kind">
            {kinds.map((k) => <option key={k} value={k}>{t('org.audit.' + k)}</option>)}
          </select>
          <select value={id} onChange={(e) => choose(kind, (e.target as HTMLSelectElement).value)} data-testid="audit-id">
            <option value="">—</option>
            {flat.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
            {grouped.filter((g) => g.options.length).map((g) => <optgroup key={g.label} label={g.label}>{g.options.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}</optgroup>)}
          </select>
          {/* The trail is the log as it stood when it was asked for: this asks again. */}
          <Button disabled={!id} onClick={() => void load()} testid="audit-load">{t('org.ops.refresh')}</Button>
          <Button disabled={!id} onClick={() => void download('/api/audit?' + query() + '&format=csv', 'audit.csv')} testid="audit-csv">{t('org.audit.csv')}</Button>
        </div>
        {entries ? (
          <table class="board audit-table" data-testid="audit-entries">
            <thead><tr><th>#</th><th>{t('org.ops.time')}</th><th>{t('org.audit.actor')}</th><th>{t('org.rings.device')}</th><th>{t('org.audit.command')}</th><th>{t('org.audit.payload')}</th></tr></thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.seq} data-testid={'audit-' + e.kind}>
                  <td>{e.seq}</td><td>{new Date(e.wall).toLocaleString()}</td><td>{e.actor.Kind} {e.actor.ID}</td><td class="muted small">{(e.device || '').slice(0, 8)}</td><td><Command kind={e.kind} /></td>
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
            {publishes.map((p) => <Button key={p.log + p.entry} onClick={() => void loadReplay(p.entry, p.record!.seq)} testid={'replay-' + p.entry}>#{p.log} · {names[p.entry] ? names[p.entry] + ' · ' : ''}{p.record!.value}</Button>)}
          </div>
          {replay ? (
            <div data-testid="replay">
              <p><strong>{replay.result.value}</strong> <span class="muted">{Object.keys(replay.result.components || {}).map((k) => `${k}: ${replay.result.components[k]}`).join(' · ')}</span></p>
              <pre class="explain">{(replay.result.explanation || []).join('\n')}</pre>
              <h3>{t('org.audit.inputs_at_publish')}</h3>
              <table class="board"><tbody>{replay.inputs.map((e) => <tr key={e.seq}><td>{e.seq}</td><td>{e.actor.Kind} {e.actor.ID}</td><td><Command kind={e.kind} /></td><td class="muted">{summarise(e)}</td></tr>)}</tbody></table>
            </div>
          ) : null}
        </section>
      ) : null}
    </div>
  );
}

/**
 * A command as the trail names it: in words, with the kind the log and its
 * CSV export hold beside it, by which a line of one is found in the other.
 */
function Command(props: { kind: string }) {
  const words = textOr('org.kind.' + props.kind, '');
  return words ? <span>{words} <small class="muted">{props.kind}</small></span> : <span>{props.kind}</span>;
}

function summarise(e: AuditEntry): string {
  const p = (e.payload || {}) as Record<string, unknown>;
  const parts: string[] = [];
  for (const k of ['value', 'code', 'mark', 'reason', 'result', 'status', 'name', 'seat', 'device', 'to', 'mode']) if (p[k] !== undefined && typeof p[k] !== 'object') parts.push(`${k}: ${String(p[k])}`);
  if (p.move && typeof p.move === 'object') parts.push('to: ' + String((p.move as { to: string }).to));
  return parts.join(' · ');
}
