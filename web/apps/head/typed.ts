// What the head judge has typed into an adjustment or deduction form and not
// added. The forms keep their own state; the publish confirmation, which
// stands outside the card, has to list it (11.5), and the server cannot,
// since it is never sent.
import { useEffect, useState } from 'preact/hooks';
import { Store, useStore } from '../../shared/store';

interface Typed { entry: string; text: string }

const forms = new Store<Record<string, Typed>>({});
let next = 0;

/** Says what a form on an entry's card holds unsent; '' when it holds nothing. */
export function useTypedForm(entry: string, text: string): void {
  const [id] = useState(() => 'f' + next++);
  useEffect(() => {
    if (!text) return;
    forms.update((f) => ({ ...f, [id]: { entry, text } }));
    return () => forms.update((f) => { const o = { ...f }; delete o[id]; return o; });
  }, [id, entry, text]);
}

/** What stands typed but not added on an entry's card. */
export function useTyped(entry: string): string[] {
  const f = useStore(forms);
  return Object.keys(f).filter((k) => f[k].entry === entry).map((k) => f[k].text);
}
