// A minimal observable value for application state, read by components
// with useStore. Small enough for the baseline devices (20.9).
import { useEffect, useState } from 'preact/hooks';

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
