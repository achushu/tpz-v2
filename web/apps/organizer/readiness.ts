// The readiness check (19.11) as the organizer's pages ask for it: the
// operations view lists its items, and the getting-ready list on the
// competition's page gives its verdict as the last step before the start. It is
// also asked for once as judging starts or goes on, whatever page is open, and
// a notice says what does not pass (19.12).
import { useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { usePoll } from '../../shared/store';
import type { Readiness, ReadinessItem } from '../../shared/orgtypes';
import { api, dismissNote, notify } from './org';

function rank(v: string): number { return v === 'fail' ? 3 : v === 'warn' ? 2 : v === 'check-manually' ? 1 : 0; }

/** The worst verdict among the items, `pass` when there are none. */
export function worstOf(items: ReadinessItem[]): string {
  return items.reduce((w, i) => (rank(i.verdict) > rank(w) ? i.verdict : w), 'pass');
}

/** The server's readiness report, asked for now and every `ms` after; and the asking, for a Refresh. */
export function useReadiness(ms: number): [Readiness | null, () => Promise<void>] {
  const [rep, setRep] = useState<Readiness | null>(null);
  const load = async () => { const r = await api<Readiness>('GET', '/api/ops/readiness'); if (r.ok) setRep(r.data); };
  usePoll(load, ms);
  return [rep, load];
}

/** Asks for the report once, as judging starts or goes on, and says what does not pass (19.12). */
export async function announceReadiness(): Promise<void> {
  dismissNote('readiness');
  const r = await api<Readiness & { error: string }>('GET', '/api/ops/readiness');
  let found = r.data.error;
  if (r.ok) {
    const items = r.data.items || [];
    found = ['fail', 'warn', 'check-manually']
      .map((v) => ({ v, n: items.filter((i) => i.verdict === v).length }))
      .filter((x) => x.n)
      .map((x) => `${t('org.ops.verdict.' + x.v)} ${x.n}`)
      .join(' · ');
    if (!found) return;
  }
  notify({ id: 'readiness', severity: 'warning', text: t('org.ops.readiness.found', { found }), link: { href: '#ops/readiness', text: t('org.ops.tab.readiness') } });
}
