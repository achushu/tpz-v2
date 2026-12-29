// What the address names inside a page. A page's part is what follows its
// name (`#events/adv-cq`, `#audit/routine/<id>`), so that another page can
// lead to a record and Back returns from it (20.14).
import { useEffect } from 'preact/hooks';

/**
 * How far down the reader was at an entry of the browser's history that showed
 * a guide, by the number `usePage` gives the entry: Back returns there. It is
 * kept for the browser tab, as the entries are, so that it outlasts a reload.
 */
export function placeOf(entry: number): number | null {
  try { const y = sessionStorage.getItem('tpz-place-' + entry); return y === null ? null : Number(y); } catch { return null; }
}
/** Keeps the place of an entry, or forgets it (null). */
export function keepPlace(entry: number, y: number | null): void {
  try { if (y === null) sessionStorage.removeItem('tpz-place-' + entry); else sessionStorage.setItem('tpz-place-' + entry, String(y)); } catch { /* no storage: Back leads to the section, or the top */ }
}

/**
 * Brings the element with this id into view when the page arrives at it: when
 * the page is drawn, and when the address names another. An empty id asks
 * for nothing. The stylesheet keeps the element clear of the header.
 */
export function useScrollTo(id: string): void {
  useEffect(() => {
    const el = id ? document.getElementById(id) : null;
    if (el) el.scrollIntoView();
  }, [id]);
}
