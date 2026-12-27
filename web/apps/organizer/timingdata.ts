// The timing page of the server (Requirement 26) as the organizer's pages
// read it: the estimates on each ring's card of the operations view, the
// statistics and measurements on the Timing page.
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { usePoll, useStore } from '../../shared/store';
import type { TimingPage } from '../../shared/orgtypes';
import { api, state } from './org';

/** A duration in nanoseconds, as the timing figures show one. */
export function secs(ns: number): string {
  const s = ns / 1e9;
  if (s >= 120) return `${Math.floor(s / 60)}m ${Math.round(s % 60)}s`;
  return s.toFixed(0) + ' s';
}

/** How long an event or a ring takes, in nanoseconds, in whole hours and minutes, as a time of day is cut to the minute. */
export function lasting(ns: number): string {
  const m = Math.max(1, Math.floor(ns / 60e9));
  return m < 60 ? t('org.timing.minutes', { m }) : t('org.timing.hours', { h: Math.floor(m / 60), m: m % 60 });
}

/** A time of day to the minute. */
export function clock(iso: string): string { return new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }); }

/** The setting of the competition's planned start; with ":" and a ring's id behind it, that ring's own (26.13). */
export const plannedStart = 'planned_start';

/**
 * The server's timing page, kept current (26.6): asked for again on every
 * change the views report that an estimate follows from — a publication, a
 * routine called, an entry or event added, withdrawn or moved, a break, a
 * pause, a planned start, one of the two settings the estimates rest on — and
 * every half minute. Nothing is asked while `active` is false.
 */
export function useTiming(active = true): TimingPage | null {
  const s = useStore(state);
  const [page, setPage] = useState<TimingPage | null>(null);
  const load = async () => { if (!active) return; const r = await api<TimingPage>('GET', '/api/timing'); if (r.ok) setPage(r.data); };
  const settings = (s.manage && s.manage.competition && s.manage.competition.settings) || {};
  useEffect(() => { void load(); }, [active,
    s.ops && s.ops.rings ? JSON.stringify(s.ops.rings.map((r) => [r.published, r.current])) : '',
    active && s.manage ? JSON.stringify((s.manage.events || []).map((e) => [e.id, e.ring, e.order, e.status, (e.entries || []).map((x) => [x.id, x.order, x.status])])) : '',
    s.manage && s.manage.competition ? s.manage.competition.status : '',
    s.manage ? (s.manage.rings || []).map((r) => (r.breaks || []).length).join() : '',
    JSON.stringify(Object.keys(settings).filter((k) => k.startsWith(plannedStart)).sort().map((k) => [k, settings[k]])),
    String(settings.default_cycle_seconds), String(settings.timing_outlier_seconds)]);
  usePoll(load, 30000, false);
  return page;
}
