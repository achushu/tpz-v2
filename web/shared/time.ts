// Time on the device: every interval is a difference of server-time
// instants (design §6.4). The device's own clock is never used for anything
// that matters.
import type { Instant as ClockInstant } from '../sync/sync';
import type { Instant, Timer } from './types';

/** Elapsed between two instants in milliseconds: monotonic within one run, wall across runs. */
export function between(a: Instant, b: Instant): number {
  if (a.run && b.run && a.run === b.run) return (b.mono - a.mono) / 1e6;
  return new Date(b.wall).getTime() - new Date(a.wall).getTime();
}

/** The timer's reading in ms at `now` (null when it has not started). */
export function timerReading(t: Timer | null | undefined, now: ClockInstant | null): number | null {
  if (!t || !t.start) return null;
  if (t.stop) return between(t.start, t.stop);
  if (!now) return null;
  return Math.max(0, between(t.start, now));
}

/** m:ss.t formatting of a duration in ms. */
export function formatClock(ms: number, tenths = true): string {
  const total = Math.floor(ms / 100) / 10;
  const m = Math.floor(total / 60);
  const s = total - m * 60;
  const sec = tenths ? s.toFixed(1) : String(Math.floor(s));
  return `${m}:${(s < 10 ? '0' : '') + sec}`;
}

/** Go durations (nanoseconds) as short text, e.g. 1m20s. */
export function formatDuration(ns: number): string {
  const s = Math.round(ns / 1e9);
  const m = Math.floor(s / 60);
  return m ? `${m}m${s - m * 60 ? (s - m * 60) + 's' : ''}` : `${s}s`;
}

/** Time of day of an instant's wall clock, for the audit-style labels. */
export function wallTime(i: Instant): string {
  const d = new Date(i.wall);
  return d.toLocaleTimeString([], { hour12: false });
}
