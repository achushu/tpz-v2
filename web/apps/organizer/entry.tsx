// What the events board and the roster share of an entry: how it stands, its
// withdrawal, and the command that may need one confirmation (13.4, 13.6,
// 3.6) with the dialog that asks.
import type { VNode } from 'preact';
import { useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { Button, Confirm } from '../../shared/ui';
import type { ManageEntry } from '../../shared/orgtypes';
import type { Answer } from '../../sync/sync';
import { command, competitorName } from './org';
import type { Undo } from './org';

export type Guarded = (kind: string, target: string, payload: Record<string, unknown>, undo?: Undo, agreed?: Set<string>) => Promise<Answer>;

type Pending = { text: string; yes: string; run: (confirm: string) => Promise<unknown>; cancel: () => void; options?: { label: string; confirm: string }[] };

/** The guarded command of a page, and its dialog, which the page draws. `via` is what sends it: `send` for a card's save, which shows a refusal at the card. */
export function useGuarded(via = command): [Guarded, VNode | null] {
  const [pending, setPending] = useState<Pending | null>(null);
  // It answers once the organizer has: with the confirmed command's answer, or
  // with the question itself when they cancelled. `agreed` collects what was
  // confirmed, by the field the question is about, so that one of many like
  // commands asks for all of them.
  const guarded: Guarded = async (kind, target, payload, undo, agreed) => {
    const a = await via(kind, target, payload, undo);
    if (a.code !== 'needs-confirmation') return a;
    const about = a.field || '';
    if (agreed && agreed.has(about)) return via(kind, target, { ...payload, confirm: 'confirmed' }, undo);
    return new Promise<Answer>((resolve) => {
      const options = a.field === 'ruleset' && String(a.message).includes('keep') ? [{ label: t('org.events.ruleset.keep'), confirm: 'keep' }, { label: t('org.events.ruleset.discard'), confirm: 'discard' }]
        : a.field === 'ruleset' ? [{ label: t('org.events.ruleset.discard'), confirm: 'discard' }] : undefined;
      setPending({ text: a.message || '', yes: t('head.confirm'), options, cancel: () => resolve(a),
        run: async (confirm) => {
          if (agreed) agreed.add(about);
          // Inputs discarded (3.6) do not come back, so that change has no undo; one that kept them is undone keeping them.
          const back = confirm === 'discard' ? undefined : confirm === 'keep' && undo ? { ...undo, steps: undo.steps.map((x) => ({ ...x, payload: { ...x.payload, confirm } })) } : undo;
          resolve(await via(kind, target, { ...payload, confirm }, back));
        } });
    });
  };
  // One step: "confirmed", or for a ruleset change the chosen handling of
  // the inputs, "keep" or "discard" (3.6).
  const confirmWith = async (confirm: string) => {
    const p = pending!; setPending(null);
    await p.run(confirm);
  };
  return [guarded, pending ? (
    <Confirm text={pending.text} yes={pending.options ? pending.options[pending.options.length - 1].label : pending.yes} danger testid="guard-confirm" onNo={() => { pending.cancel(); setPending(null); }}
      onYes={() => void confirmWith(pending.options ? pending.options[pending.options.length - 1].confirm : 'confirmed')}>
      {pending.options && pending.options.length > 1 ? <div class="actions">{pending.options.slice(0, -1).map((o) => <Button key={o.confirm} kind="danger" onClick={() => void confirmWith(o.confirm)} testid={'confirm-' + o.confirm}>{o.label}</Button>)}</div> : null}
    </Confirm>
  ) : null];
}

/** An entry withdrawn from its event, or reinstated in it (13.5), with its undo. */
export function setEntryStatus(guarded: Guarded, x: ManageEntry, status: 'active' | 'withdrawn'): void {
  void guarded('entry.update', x.id, { id: x.id, status }, {
    label: t(status === 'active' ? 'org.undo.reinstate' : 'org.undo.withdraw', { name: competitorName(x) }),
    steps: [{ kind: 'entry.update', target: x.id, payload: { id: x.id, status: x.status } }],
  });
}

/** How an entry stands, after its name: withdrawn, or its routine's state, result and inputs, and whether its ring has passed it (13.11). */
export function EntryState(props: { entry: ManageEntry }) {
  const x = props.entry;
  return <>{x.status !== 'active' ? x.status : x.state}{x.result ? ' ' + x.result : ''}{x.has_inputs && x.state !== 'published' ? ' · ' + t('org.events.has_inputs') : ''}{x.behind ? <span class="warn"> · {t('org.events.behind')}</span> : null}</>;
}
