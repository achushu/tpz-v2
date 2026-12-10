// A minimal observable value for application state, read by components
// with useStore. Small enough for the baseline devices (20.9). The hooks the
// applications share stand beside it: a tick for what counts time, a poll
// for what is asked of the server now and then, and a draft of a value that
// is being edited.
import { useEffect, useRef, useState } from 'preact/hooks';

export class Store<T> {
  private listeners = new Set<(v: T) => void>();
  constructor(private value: T) {}
  get(): T { return this.value; }
  set(v: T): void { this.value = v; this.listeners.forEach((l) => l(v)); }
  update(f: (v: T) => T): void { this.set(f(this.value)); }
  subscribe(l: (v: T) => void): () => void { this.listeners.add(l); return () => { this.listeners.delete(l); }; }
}

export function useStore<T>(s: Store<T>): T {
  const [v, setV] = useState(s.get());
  useEffect(() => {
    // The store may have changed between the render and this effect.
    const unsubscribe = s.subscribe(setV);
    setV(s.get());
    return unsubscribe;
  }, [s]);
  return v;
}

/** Re-renders a component every `ms` while mounted (running timers). */
export function useTick(ms: number, on = true): number {
  const [n, setN] = useState(0);
  useEffect(() => {
    if (!on) return;
    const id = window.setInterval(() => setN((x) => x + 1), ms);
    return () => window.clearInterval(id);
  }, [ms, on]);
  return n;
}

/**
 * Calls `load` every `ms` while the component is mounted, and once when it
 * mounts unless `first` is false: what a page keeps asking the server for
 * outside the sync views. Each call is of the latest `load`.
 */
export function usePoll(load: () => unknown, ms: number, first = true): void {
  const latest = useRef(load);
  latest.current = load;
  useEffect(() => {
    if (first) void latest.current();
    const id = window.setInterval(() => void latest.current(), ms);
    return () => window.clearInterval(id);
  }, [ms]);
}

/**
 * A value being edited before it is saved: it starts as `value`, changes as
 * the user types, and is `value` again whenever that changes — after the
 * save, or when the server's view brings another.
 */
export function useDraft<T>(value: T): [T, (v: T) => void] {
  const [draft, setDraft] = useState(value);
  const [seen, setSeen] = useState(value);
  if (seen !== value) { setSeen(value); setDraft(value); }
  return [draft, setDraft];
}
