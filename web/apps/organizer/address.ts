// What the address names inside a page. A page's part is what follows its
// name (`#events/adv-cq`, `#audit/routine/<id>`), so that another page can
// lead to a record and Back returns from it (20.14).
import { useEffect } from 'preact/hooks';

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
