// Events, rings and entries (39.1, 39.2, 38; Requirement 13): rings created,
// renamed, reordered and retired; events created, renamed, reordered, moved
// between rings with the layout check, retired, given a ruleset version
// (guarded when routines have inputs, 3.6) and the pairing switch (23.14);
// entries added, moved, reordered, withdrawn and reinstated, their
// declarations corrected (9.5); split and merge as create plus move
// (design §7). Every change is live and the current routine is guarded
// (13.3, 13.4); every change can be undone (13.9). What is typed or chosen in
// a ring's card and an event's is saved with the card (20.19); moving, retiring
// and what is done with entries is done at once. The address
// can name an event by its key (`#events/adv-cq`), which opens its card (20.14).
import type { ComponentChildren } from 'preact';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button, Field, Modal } from '../../../shared/ui';
import type { Clash, CompetitorRecord, Estimate, ManageEntry, ManageEvent, ManageRing, ManageRuleset, ManageView, RingEstimate } from '../../../shared/orgtypes';
import { rejection } from '../../../sync/sync';
import { competitorName, competitorOf, create, enter, labelCategories, leave, newKey, offerUndo, saveSettings, send, showError, state, takeBack, unsaved } from '../org';
import type { Step } from '../org';
import { useScrollTo } from '../address';
import { EntryState, setEntryStatus, useGuarded } from '../entry';
import type { Guarded } from '../entry';
import { clock, lasting, plannedStart, useTiming } from '../timingdata';
import { RingFinish, startField, startPatch } from '../ringtimes';
import { outcome, SaveCard, Setting, together, useCard } from '../setting';
import type { Card, CardField } from '../setting';
import { CompetitorChoice } from '../choice';

/** A place among siblings, as the server takes one; none is the last. */
type Place = { before: string } | { after: string };

/** The place a record has in its order, to put it back there: behind the one it follows, or before the one it leads. */
function placeIn(list: { id: string }[], id: string): Place | undefined {
  const i = list.findIndex((x) => x.id === id);
  return i > 0 ? { after: list[i - 1].id } : list[1] ? { before: list[1].id } : undefined;
}

/** An event's number: its place among the active events of its ring; one retired has none. */
function numberOf(events: ManageEvent[], e: ManageEvent): number | '' {
  return e.status === 'active' ? events.filter((o) => o.ring === e.ring && o.status === 'active').indexOf(e) + 1 : '';
}

/** How far an event is: on the floor, done, not begun, or how many of its results are published; the entries its ring has passed (13.11), and those `clashing` with another ring (26.12). */
function Progress(props: { event: ManageEvent; clashing: number }) {
  const entries = (props.event.entries || []).filter((x) => x.status === 'active');
  if (!entries.length || props.event.status !== 'active') return null;
  const published = entries.filter((x) => x.state === 'published').length;
  const behind = entries.filter((x) => x.behind).length;
  const current = entries.some((x) => x.current);
  const count = t('org.ops.progress', { published, total: entries.length });
  return (
    <span data-testid="event-progress">
      {current ? [' · ', <strong key="floor" class="warn">{t('org.events.on_floor')}</strong>] : null}
      {' · '}{current ? count : published === entries.length ? <span class="ok">{t('org.events.done')}</span> : published || behind ? count : t('org.events.upcoming')}
      {behind ? [' · ', <span key="behind" class="warn">{t('org.events.behind.count', { n: behind })}</span>] : null}
      {props.clashing ? [' · ', <span key="clash" class="warn">{t('org.events.clashes', { n: props.clashing })}</span>] : null}
    </span>
  );
}

// How long a moved row pulses: the animation of the stylesheet, `moved-a`.
const pulseTime = 1600;

/**
 * The class of a row whose event or entry has just changed its place (20.23),
 * whoever moved it, and by an undo too. A record's order key changes only when
 * it is moved itself (design §3), so the rows it passed do not pulse. Two
 * names for one animation, so that the next move starts it again.
 */
function useMoved(events: ManageEvent[]): (id: string) => string {
  const places = useRef<Map<string, string> | null>(null);
  const [moved, setMoved] = useState<{ ids: Set<string>; n: number }>({ ids: new Set(), n: 0 });
  useLayoutEffect(() => {
    const before = places.current;
    const now = new Map<string, string>();
    for (const e of events) {
      now.set(e.id, e.ring + ' ' + e.order);
      for (const x of e.entries || []) now.set(x.id, e.id + ' ' + x.order);
    }
    places.current = now;
    const ids = [...now.keys()].filter((id) => before && before.has(id) && before.get(id) !== now.get(id));
    if (ids.length) setMoved((m) => ({ ids: new Set(ids), n: m.n + 1 }));
  }, [events]);
  // Over, the class goes, or a row drawn anew later would pulse again.
  useEffect(() => {
    if (!moved.n) return;
    const id = window.setTimeout(() => setMoved((m) => ({ ...m, ids: new Set() })), pulseTime);
    return () => window.clearTimeout(id);
  }, [moved.n]);
  return (id) => (moved.ids.has(id) ? (moved.n % 2 ? 'moved-a' : 'moved-b') : '');
}

/**
 * The card of the event that is open (none while there is no event), saved in
 * one command: the server checks a style against the ruleset sent with it. The
 * page holds it, not the card as it is drawn, so that an event moved to another
 * ring takes with it what is not saved.
 */
function useEventCard(m: ManageView, e: ManageEvent | undefined, guarded: Guarded): Card {
  const ref = (r: { id: string; version: number }) => r.id + '/' + r.version;
  return useCard(e ? 'event:' + e.id : '', e ? e.name : '', (draft) => {
    if (!e) return {};
    const rulesets = m.rulesets || [];
    const own = ref(e.ruleset);
    const chosen = String(draft('ruleset') ?? own);
    const allows = rulesets.some((r) => ref(r) === chosen && r.pairing);
    return {
      name: { label: t('org.events.event.name'), value: e.name, required: true },
      style: { label: t('org.events.event.style'), value: e.style || '' },
      ruleset: { label: t('org.events.event.ruleset'), value: own, options: rulesets.map((r) => ({ value: ref(r), label: r.name + ' v' + r.version })) },
      ...Object.fromEntries(labelCategories.map(({ key, field }): [string, CardField] => ['label:' + key,
        { label: t('org.label.' + field), value: (e.labels || {})[key] || '', options: [{ value: '', label: '—' }].concat((m.labels[key] || []).map((l) => ({ value: l, label: l }))) }])),
      // Another ruleset puts the pairing to its default, which is on where it allows pairs (23.14).
      ...(allows ? { pairing: { label: t('org.events.pairing'), value: chosen === own ? e.pairing_allowed : true } } : {}),
    };
  }, async (changed, v) => {
    if (!e) return { saved: [] };
    const now: Record<string, unknown> = {};
    const before: Record<string, unknown> = {};
    if (changed.includes('name')) { now.name = v.name; before.name = e.name; }
    if (changed.includes('style')) { now.style = v.style; before.style = e.style || ''; }
    const labels = { ...(e.labels || {}) };
    for (const { key } of labelCategories) {
      if (!changed.includes('label:' + key)) continue;
      if (v['label:' + key]) labels[key] = String(v['label:' + key]); else delete labels[key];
      now.labels = labels; before.labels = e.labels || {};
    }
    if (changed.includes('ruleset')) {
      const [id, version] = String(v.ruleset).split('/');
      now.ruleset = { id, version: Number(version) }; before.ruleset = e.ruleset; before.pairing_allowed = e.pairing_allowed;
    }
    if (changed.includes('pairing')) { now.pairing_allowed = v.pairing; before.pairing_allowed = e.pairing_allowed; }
    const label = t(changed.join() === 'name' ? 'org.undo.rename' : 'org.undo.edit', { name: e.name });
    return outcome(await guarded('event.update', e.id, { id: e.id, ...now }, { label, steps: [{ kind: 'event.update', target: e.id, payload: { id: e.id, ...before } }] }), changed);
  });
}

/**
 * `part` is what the address names after the page: an event's key, whose card
 * is opened and brought into view.
 */
export function EventsPage(props: { part?: string }) {
  const s = useStore(state);
  const m = s.manage!;
  const rings = (m.rings || []);
  const events = (m.events || []);
  const [guarded, guardDialog] = useGuarded();
  const [guardedSave, saveDialog] = useGuarded(send);
  const held = useStore(unsaved);
  const moved = useMoved(events);
  const [newRing, setNewRing] = useState('');
  const [newEvent, setNewEvent] = useState<{ ring: string; name: string; ruleset: string; style: string } | null>(null);
  const named = props.part ? events.find((e) => e.key === props.part) : undefined;
  // The event whose edit card is open; the card sits under its row.
  const [selected, setSelected] = useState(named ? named.id : '');
  const [moving, setMoving] = useState('');
  const [showRetired, setShowRetired] = useState(!!named && named.status !== 'active');
  // Another event named while the page is open is opened as the first was.
  useEffect(() => { if (named) { setSelected(named.id); if (named.status !== 'active') setShowRetired(true); } }, [named && named.id]);
  useScrollTo(named ? 'event-' + named.key : '');
  const card = useEventCard(m, events.find((e) => e.id === selected), guardedSave);
  // Another event's card in place of the open one, or none.
  const select = (id: string) => leave(['event:' + selected], () => setSelected(id));

  // An event moved in its ring's order or to another ring's (13.2).
  const moveEvent = (e: ManageEvent, to: { ring?: string; place?: Place }) => {
    const place = placeIn(events.filter((o) => o.ring === e.ring), e.id);
    void guarded('event.update', e.id, { id: e.id, ...to }, { label: t('org.undo.move', { name: e.name }), steps: [{ kind: 'event.update', target: e.id, payload: { id: e.id, ring: e.ring, place } }] });
  };
  const unfinished = !!m.competition && m.competition.status !== 'finished';
  const timing = useTiming(unfinished);
  const estimates = new Map(((unfinished && timing && timing.estimates) || []).map((e) => [e.ring, e]));

  const clashes = new Map<string, Clash[]>();
  for (const c of (unfinished && timing && timing.clashes) || []) clashes.set(c.entry, (clashes.get(c.entry) || []).concat(c));

  const toMove = events.find((e) => e.id === moving);
  // One with an unsaved card stays in the list when it is retired (20.19).
  const ringEvents = (ring: string) => events.filter((e) => e.ring === ring && (showRetired || e.status === 'active' || held['event:' + e.id]));
  const shownRings = rings.filter((r) => showRetired || r.status === 'active' || held['ring:' + r.id] || events.some((e) => e.ring === r.id && held['event:' + e.id]));

  return (
    <div class="page events" data-testid="events">
      <section class="card">
        <div class="row-fields">
          <h2>{t('org.events.rings')}</h2>
          <input type="text" placeholder={t('org.events.ring.new')} value={newRing} onInput={(e) => setNewRing(e.currentTarget.value)} data-testid="ring-new-name" />
          <Button kind="primary" disabled={!newRing.trim()} onClick={() => { const name = newRing.trim(); void create('ring.create', { key: newKey('rings', name), name }, t('org.undo.add', { name })); setNewRing(''); }} testid="ring-create">{t('org.events.ring.create')}</Button>
          <label><input type="checkbox" checked={showRetired} onChange={(e) => setShowRetired(e.currentTarget.checked)} data-testid="show-retired" /> {t('org.roster.retired')}</label>
          <a href="#rulesets" data-testid="to-rulesets">{t('org.rulesets.title')}</a>
        </div>
      </section>
      {shownRings.map((r, i, all) => (
        <RingBlock key={r.id} ring={r} settings={m.competition!.settings || {}} events={ringEvents(r.id)} place={placeIn(rings, r.id)} estimate={estimates.get(r.id)} at={timing ? timing.at : ''} clashes={clashes} planning={unfinished} moved={moved}
          prev={i > 0 ? all[i - 1] : null} next={i < all.length - 1 ? all[i + 1] : null}
          onNewEvent={() => setNewEvent({ ring: r.id, name: '', ruleset: m.rulesets && m.rulesets[0] ? m.rulesets[0].id + '/' + m.rulesets[0].version : '', style: '' })}
          selected={selected} onSelect={(e) => select(selected === e.id ? '' : e.id)} guarded={guarded} onMove={moveEvent}
          detail={(e) => <EventDetail key={e.id} event={e} card={card} rings={rings} rulesets={m.rulesets || []} competitors={m.competitors || []} events={events} clashes={clashes} moved={moved} guarded={guarded} onMoveTo={() => setMoving(e.id)} onClose={() => select('')} />} />
      ))}
      {newEvent ? (
        <Modal form onClose={() => setNewEvent(null)} testid="event-form">
          <h2>{t('org.events.event.new')}</h2>
          <Field label={t('org.events.event.name')}><input type="text" value={newEvent.name} onInput={(e) => setNewEvent({ ...newEvent, name: e.currentTarget.value })} data-testid="event-name" /></Field>
          <Field label={t('org.events.event.ruleset')}>
            <select value={newEvent.ruleset} onChange={(e) => setNewEvent({ ...newEvent, ruleset: e.currentTarget.value })} data-testid="event-ruleset">
              {(m.rulesets || []).map((r) => <option key={r.id + r.version} value={r.id + '/' + r.version}>{r.name} v{r.version}</option>)}
            </select></Field>
          <Field label={t('org.events.event.style')}><input type="text" value={newEvent.style} onInput={(e) => setNewEvent({ ...newEvent, style: e.currentTarget.value })} data-testid="event-style" /></Field>
          <div class="actions">
            <Button onClick={() => setNewEvent(null)}>{t('head.cancel')}</Button>
            <Button kind="primary" disabled={!newEvent.name.trim()} testid="event-create" onClick={() => {
              const [rid, rv] = newEvent.ruleset.split('/');
              const name = newEvent.name.trim();
              void create('event.create', { key: newKey('events', name), name, ring: newEvent.ring, ruleset: { id: rid, version: Number(rv) }, style: newEvent.style.trim(), labels: {} }, t('org.undo.add', { name }));
              setNewEvent(null);
            }}>{t('org.events.event.create')}</Button>
          </div>
        </Modal>
      ) : null}
      {toMove ? <MoveDialog event={toMove} rings={rings.filter((r) => r.status === 'active')} events={events} onMove={(to) => { setMoving(''); moveEvent(toMove, to); }} onClose={() => setMoving('')} /> : null}
      {guardDialog}
      {saveDialog}
    </div>
  );
}

/**
 * An event moved straight to a place in the order of any ring (13.2, 20.17):
 * the ring, its own at first, and then the event it goes before, or last. The
 * place it has already is not to be chosen.
 */
function MoveDialog(props: { event: ManageEvent; rings: ManageRing[]; events: ManageEvent[]; onMove: (to: { ring: string; place?: Place }) => void; onClose: () => void }) {
  const [ring, setRing] = useState(props.event.ring);
  const order = props.events.filter((e) => e.ring === ring && e.status === 'active');
  const others = order.filter((e) => e.id !== props.event.id);
  const at = order.findIndex((e) => e.id === props.event.id);
  const last = others[others.length - 1];
  return (
    <Modal onClose={props.onClose} testid="move-dialog">
      <h2>{t('org.events.move.title', { n: numberOf(props.events, props.event), name: props.event.name })}</h2>
      <div class="row-fields tabs">
        {props.rings.map((r) => <Button key={r.id} kind={ring === r.id ? 'primary' : 'plain'} onClick={() => setRing(r.id)} testid={'move-ring-' + r.key}>{r.name}</Button>)}
      </div>
      <div class="places">
        {others.map((o) => (
          <Button key={o.id} disabled={at >= 0 && order[at + 1] === o} onClick={() => props.onMove({ ring, place: { before: o.id } })} testid={'place-before-' + o.key}>
            {t('org.events.place.before', { n: numberOf(props.events, o), name: o.name })}{(o.entries || []).some((x) => x.current) ? <strong class="warn"> · {t('org.events.on_floor')}</strong> : null}
          </Button>
        ))}
        <Button disabled={at >= 0 && at === order.length - 1} onClick={() => props.onMove({ ring, place: last ? { after: last.id } : undefined })} testid="place-last">{t('org.events.place.last')}</Button>
      </div>
      <div class="actions"><Button onClick={props.onClose}>{t('head.cancel')}</Button></div>
    </Modal>
  );
}

/** A ring's card, with its events. `place` is where it stands among all the rings, for its undo. */
function RingBlock(props: { ring: ManageRing; settings: Record<string, unknown>; events: ManageEvent[]; place?: Place; estimate?: RingEstimate; at: string; clashes: Map<string, Clash[]>; planning: boolean; moved: (id: string) => string; prev: ManageRing | null; next: ManageRing | null; onNewEvent: () => void; selected: string; onSelect: (e: ManageEvent) => void; detail: (e: ManageEvent) => ComponentChildren; guarded: Guarded; onMove: (e: ManageEvent, to: { place: Place }) => void }) {
  const r = props.ring;
  // The planned start can be changed until the competition is finished, though the estimates count from it only until the ring begins (26.13).
  const card = useCard('ring:' + r.id, r.name, (draft) => ({
    name: { label: t('org.setup.name'), value: r.name, required: true },
    ...((props.planning && r.status === 'active') || draft('start') !== undefined ? { start: startField(props.settings, r.id) } : {}),
  }), async (changed, v) => {
    const steps: Step[] = [];
    const parts = [];
    if (changed.includes('name')) {
      const a = await send('ring.update', r.id, { id: r.id, name: v.name });
      if (a.accepted) steps.push({ kind: 'ring.update', target: r.id, payload: { id: r.id, name: r.name } });
      parts.push(outcome(a, ['name'], t('org.setup.name')));
    }
    if (changed.includes('start')) {
      const { patch, back } = startPatch(props.settings, v.start, r.id);
      const a = await saveSettings(patch);
      if (a.accepted) steps.push(back);
      parts.push(outcome(a, ['start'], t('org.timing.start')));
    }
    const label = steps.length > 1 ? 'org.undo.edit' : steps[0] && steps[0].kind === 'ring.update' ? 'org.undo.rename' : 'org.undo.start';
    if (steps.length) offerUndo({ label: t(label, { name: r.name }), steps });
    return together(parts);
  });
  const starts = new Map(((props.estimate && props.estimate.events) || []).map((x) => [x.event, x]));
  const update = (patch: Record<string, unknown>, label: string, before: Record<string, unknown>) =>
    void props.guarded('ring.update', r.id, { id: r.id, ...patch }, { label, steps: [{ kind: 'ring.update', target: r.id, payload: { id: r.id, ...before } }] });
  const move = (place: Place) => update({ place }, t('org.undo.move', { name: r.name }), { place: props.place });
  return (
    <SaveCard card={card} testid={'ring-' + r.key} class={r.status !== 'active' ? 'retired' : ''} head={<small class="muted">{r.key} · {r.status}</small>}>
      <div class="row-fields">
        <Setting card={card} name="name" testid="ring-name" inline />
        {/* Grey while it is the competition's. */}
        {card.fields.start ? <Setting card={card} name="start" testid="ring-start" inline class={props.settings[plannedStart + ':' + r.id] ? '' : 'muted'} /> : null}
        {props.estimate ? <RingFinish estimate={props.estimate} at={props.at} /> : null}
        {/* A row that can be moved has both arrows, so that they keep their places down the list; the one with nowhere to go is disabled (20.21). */}
        <Button disabled={!props.prev} onClick={() => move({ before: props.prev!.id })} testid="ring-up">↑</Button>
        <Button disabled={!props.next} onClick={() => move({ after: props.next!.id })} testid="ring-down">↓</Button>
        {r.status === 'active' ? <Button onClick={() => update({ status: 'retired' }, t('org.undo.retire', { name: r.name }), { status: 'active' })} testid="ring-retire">{t('org.events.retire')}</Button> : <Button onClick={() => update({ status: 'active' }, t('org.undo.reinstate', { name: r.name }), { status: 'retired' })}>{t('org.events.reinstate')}</Button>}
        {r.status === 'active' ? <Button kind="primary" onClick={props.onNewEvent} testid="event-new">{t('org.events.event.new')}</Button> : null}
      </div>
      <table class="board">
        <tbody>
          {props.events.map((e, i) => [
            <tr key={e.id} data-testid={'event-' + e.key} id={'event-' + e.key} class={`clickable ${e.status !== 'active' ? 'retired' : ''} ${props.selected === e.id ? 'open' : ''} ${props.moved(e.id)}`}
              onClick={(ev) => { if (!(ev.target as Element).closest('a, button')) props.onSelect(e); }}>
              <td class="muted" data-testid="event-number">{numberOf(props.events, e)}</td>
              <td><a href="#events" onClick={(ev) => { ev.preventDefault(); props.onSelect(e); }} data-testid="event-open">{e.name}</a> {e.status !== 'active' ? <small class="muted">({e.status})</small> : null}</td>
              <td class="muted">{e.ruleset.id} v{e.ruleset.version}{e.style ? ' · ' + e.style : ''}</td>
              <td class="muted">{(e.entries || []).filter((x) => x.status === 'active').length} {t('org.events.entries')}<Progress event={e} clashing={(e.entries || []).filter((x) => props.clashes.has(x.id)).length} />{e.layout && !e.layout.valid ? <span class="bad"> · <a href={'#rings/' + r.key} class="bad" data-testid="to-seats">{t('org.events.layout.invalid')}</a></span> : null}</td>
              <EventStart estimate={starts.get(e.id)} />
              <td>
                <Button disabled={i === 0} onClick={() => props.onMove(e, { place: { before: props.events[i - 1].id } })} testid="event-up">↑</Button>
                <Button disabled={i === props.events.length - 1} onClick={() => props.onMove(e, { place: { after: props.events[i + 1].id } })} testid="event-down">↓</Button>
              </td>
            </tr>,
            props.selected === e.id ? <tr key={e.id + '/detail'} class="event-detail-row"><td colSpan={6}>{props.detail(e)}</td></tr> : null,
          ])}
        </tbody>
      </table>
    </SaveCard>
  );
}

/** When an event still to come is estimated to start and how long it takes, with what the estimate rests on (26.1, 26.5, 26.13). */
function EventStart(props: { estimate?: Estimate }) {
  const x = props.estimate;
  return <td class="muted" title={x ? `${x.basis} · ${t('org.timing.samples', { n: x.samples })}` : undefined} data-testid="event-start">{x ? (x.start ? t('org.events.starts', { time: clock(x.start) }) + ' · ' + lasting(x.length || 0) : t('org.timing.about', { time: lasting(x.length || 0) })) : ''}</td>;
}

/** The card of the open event: what is saved with it, and its entries, on which everything is done at once. */
function EventDetail(props: { event: ManageEvent; card: Card; rings: ManageRing[]; rulesets: ManageRuleset[]; competitors: CompetitorRecord[]; events: ManageEvent[]; clashes: Map<string, Clash[]>; moved: (id: string) => string; guarded: Guarded; onMoveTo: () => void; onClose: () => void }) {
  const { event: e, card } = props;
  const [addCompetitor, setAddCompetitor] = useState('');
  // The entry whose actions are open.
  const [acting, setActing] = useState('');
  const [declaring, setDeclaring] = useState<ManageEntry | null>(null);
  const [split, setSplit] = useState<{ name: string; entries: Set<string> } | null>(null);
  const [mergeInto, setMergeInto] = useState('');
  const entries = (e.entries || []);
  const active = entries.filter((x) => x.status === 'active');
  const actingOn = active.find((x) => x.id === acting);
  const rs = props.rulesets.find((r) => r.id === e.ruleset.id && r.version === e.ruleset.version);
  const ring = props.rings.find((r) => r.id === e.ring);
  const update = (payload: Record<string, unknown>, undo?: Record<string, unknown>, label?: string) =>
    props.guarded('event.update', e.id, { id: e.id, ...payload }, undo ? { label: label || t('org.undo.edit', { name: e.name }), steps: [{ kind: 'event.update', target: e.id, payload: { id: e.id, ...undo } }] } : undefined);
  // Puts an entry back in this event, at the place it has among the entries given.
  const back = (x: ManageEntry, among: ManageEntry[]): Step => ({ kind: 'entry.update', target: x.id, payload: { id: x.id, event: e.id, place: placeIn(among, x.id) } });
  // An entry moved in the order, or to another event.
  const moveEntry = (x: ManageEntry, to: { event?: string; place?: Place }) =>
    void props.guarded('entry.update', x.id, { id: x.id, ...to }, { label: t('org.undo.move', { name: competitorName(x) }), steps: [back(x, entries)] });
  // Moves entries to another event in order, and stops at the first that does not move, saying why
  // and how far it got. A confirmation is asked once for all the entries it is true of. It answers with
  // the steps that put back those that moved, the last first, each at the place it had when it left.
  const moveAll = async (list: ManageEntry[], event: string): Promise<{ all: boolean; undo: Step[] }> => {
    const agreed = new Set<string>();
    const undo: Step[] = [];
    let here = entries;
    for (const [n, x] of list.entries()) {
      const a = await props.guarded('entry.update', x.id, { id: x.id, event }, undefined, agreed);
      if (a.accepted) {
        undo.unshift(back(x, here));
        here = here.filter((o) => o.id !== x.id);
        continue;
      }
      const why = a.code === 'needs-confirmation' ? '' : competitorName(x) + ': ' + rejection(a);
      showError([why, n ? t('org.events.move_stopped', { n, total: list.length }) : ''].filter(Boolean).join(' '));
      return { all: false, undo };
    }
    return { all: true, undo };
  };
  // An entry moved straight to a place in the order (13.2, 20.17): before the entry that stands there when
  // it moves up, after it when it moves down.
  const moveTo = (x: ManageEntry, i: number, j: number) => {
    if (j === i || j < 0 || j >= entries.length) return;
    moveEntry(x, { place: j < i ? { before: entries[j].id } : { after: entries[j].id } });
  };
  const doSplit = async () => {
    if (!split || !split.name.trim() || !split.entries.size) return;
    const id = await create('event.create', { key: newKey('events', split.name), name: split.name.trim(), ring: e.ring, ruleset: e.ruleset, style: e.style || '', labels: e.labels || {}, place: { after: e.id } });
    if (!id) return;
    setSplit(null);
    const { undo } = await moveAll(entries.filter((x) => split.entries.has(x.id)), id);
    offerUndo({ label: t('org.undo.split', { name: e.name }), steps: undo.concat(takeBack('event', id)) });
  };
  const doMerge = async () => {
    const into = props.events.find((o) => o.id === mergeInto);
    if (!into) return;
    // A competitor has one entry in an event, so these could not move: nothing is moved before it is settled.
    const there = new Set((into.entries || []).map((x) => x.competitor));
    const both = active.filter((x) => there.has(x.competitor));
    if (both.length) { showError(t('org.events.merge_both', { event: into.name, names: both.map((x) => competitorName(x)).join(', ') })); return; }
    const { all, undo } = await moveAll(active, into.id);
    const retired = all && (await props.guarded('event.update', e.id, { id: e.id, status: 'retired' })).accepted;
    if (retired) undo.unshift({ kind: 'event.update', target: e.id, payload: { id: e.id, status: 'active' } });
    if (undo.length) offerUndo({ label: t('org.undo.merge', { name: e.name }), steps: undo });
    if (!retired) return;
    setMergeInto('');
    props.onClose();
  };
  return (
    <SaveCard card={card} testid={'event-detail-' + e.key} class="event-detail" head={<>
      <small class="muted">{e.key} · {e.ring_name} · {e.status}</small>
      <span class="spacer" />
      {e.status === 'active' ? <Button onClick={props.onMoveTo} testid="event-move">{t('org.events.move')}</Button> : null}
      <Button onClick={props.onClose} testid="event-close">{t('org.close')}</Button>
    </>}>
      <div class="form-grid">
        <Setting card={card} name="name" testid="detail-name" />
        <Setting card={card} name="style" testid="detail-style" />
        <Setting card={card} name="ruleset" testid="detail-ruleset" />
        {labelCategories.map(({ key, field }) => <Setting key={key} card={card} name={'label:' + key} testid={'detail-label-' + field} />)}
        {card.fields.pairing ? <Setting card={card} name="pairing" testid="detail-pairing" /> : null}
      </div>
      {e.layout && !e.layout.valid ? <p class="bad" data-testid="layout-problem">{t('org.events.layout.invalid')}: {(e.layout.problems || []).join('; ')} {ring ? <a href={'#rings/' + ring.key} data-testid="layout-seats">{t('org.events.layout.seats', { ring: ring.name })}</a> : null}</p> : null}
      <h3>{t('org.events.entries')} ({active.length})</h3>
      <table class="board" data-testid="entries">
        <tbody>
          {entries.map((x, i) => (
            <tr key={x.id} data-testid={'entry-' + x.key} class={`${x.status !== 'active' ? 'retired' : ''} ${x.current ? 'current' : ''} ${props.moved(x.id)}`} data-state={x.state}>
              <td>{x.status === 'active' && entries.length > 1 ? (
                <select class="place" value={String(i)} onChange={(ev) => moveTo(x, i, Number(ev.currentTarget.value))} data-testid="entry-place" aria-label={t('org.events.place')} title={t('org.events.place')}>
                  {entries.map((_, j) => <option key={j} value={String(j)}>{j + 1}</option>)}
                </select>
              ) : i + 1}</td>
              <td>{competitorName(x)}{bibOf(x)} {x.current ? <strong class="warn">· {t('org.events.on_floor')}</strong> : null}</td>
              <td class="muted"><EntryState entry={x} />{(props.clashes.get(x.id) || []).map((c) => <div key={c.ring_name + c.event_name} class="warn" data-testid="entry-clash">{t('org.events.clash', { ring: c.ring_name, event: c.event_name, time: c.on_floor ? t('org.events.on_floor') : clock(c.start) })}</div>)}</td>
              <td class="muted">{x.declared ? x.declared.join(' | ') : ''}</td>
              <td>
                {x.status === 'active' ? <Button disabled={i === 0} onClick={() => moveTo(x, i, i - 1)} testid="entry-up">↑</Button> : null}
                {x.status === 'active' ? <Button disabled={i === entries.length - 1} onClick={() => moveTo(x, i, i + 1)} testid="entry-down">↓</Button> : null}
                {x.status !== 'active' && competitorOf(x.competitor)?.status === 'active' ? <Button onClick={() => setEntryStatus(props.guarded, x, 'active')} testid="entry-reinstate">{t('org.events.reinstate')}</Button> : null}
                {x.status === 'active' ? <Button onClick={() => setActing(x.id)} title={t('org.events.entry.more')} testid="entry-more">⋮</Button> : null}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div class="row-fields">
        <CompetitorChoice competitors={props.competitors.filter((c) => c.status === 'active' && !entries.some((x) => x.competitor === c.id))} value={addCompetitor} onChange={setAddCompetitor} placeholder={t('org.events.add_entry')} testid="entry-add-competitor" />
        <Button kind="primary" disabled={!addCompetitor} testid="entry-add" onClick={() => { const comp = props.competitors.find((c) => c.id === addCompetitor)!; void enter(e, comp); setAddCompetitor(''); }}>{t('org.events.add')}</Button>
        <span class="spacer" />
        <Button onClick={() => setSplit({ name: e.name + ' B', entries: new Set() })} testid="event-split">{t('org.events.split')}</Button>
        <select value={mergeInto} onChange={(ev) => setMergeInto(ev.currentTarget.value)} data-testid="event-merge-into">
          <option value="">{t('org.events.merge_into')}</option>
          {props.events.filter((o) => o.id !== e.id && o.status === 'active' && o.ruleset.id === e.ruleset.id && o.ruleset.version === e.ruleset.version).map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
        </select>
        <Button disabled={!mergeInto} onClick={() => leave([card.id], () => void doMerge())} testid="event-merge">{t('org.events.merge')}</Button>
        {e.status === 'active' ? <Button onClick={() => void update({ status: 'retired' }, { status: 'active' }, t('org.undo.retire', { name: e.name }))} testid="event-retire">{t('org.events.retire')}</Button>
          : ring && ring.status === 'active' ? <Button onClick={() => void update({ status: 'active' }, { status: 'retired' }, t('org.undo.reinstate', { name: e.name }))} testid="event-reinstate">{t('org.events.reinstate')}</Button> : null}
      </div>
      {split ? (
        <Modal form onClose={() => setSplit(null)} testid="split-dialog">
          <h2>{t('org.events.split.title')}</h2>
          <p class="muted">{t('org.events.split.text')}</p>
          <Field label={t('org.events.event.name')}><input type="text" value={split.name} onInput={(ev) => setSplit({ ...split, name: ev.currentTarget.value })} data-testid="split-name" /></Field>
          {active.map((x) => <label key={x.id} class="check"><input type="checkbox" checked={split.entries.has(x.id)} onChange={(ev) => { const set = new Set(split.entries); if (ev.currentTarget.checked) set.add(x.id); else set.delete(x.id); setSplit({ ...split, entries: set }); }} data-testid={'split-' + x.key} /> {competitorName(x)}</label>)}
          <div class="actions"><Button onClick={() => setSplit(null)}>{t('head.cancel')}</Button><Button kind="primary" disabled={!split.entries.size || !split.name.trim()} onClick={() => void doSplit()} testid="split-go">{t('org.events.split')}</Button></div>
        </Modal>
      ) : null}
      {actingOn ? (
        <Modal onClose={() => setActing('')} testid="entry-actions">
          <h2>{e.name} · {competitorName(actingOn)}</h2>
          <div class="places">
            {rs && rs.difficulty && actingOn.state !== 'published' ? <Button onClick={() => { setActing(''); setDeclaring(actingOn); }} testid="entry-declare">{t('org.events.declaration')}</Button> : null}
            {/* What was scored under this event stays in it (13.1). */}
            {!actingOn.has_inputs && actingOn.state !== 'published' ? (
              <select value="" onChange={(ev) => { const to = ev.currentTarget.value; if (to) { setActing(''); moveEntry(actingOn, { event: to }); } }} data-testid="entry-move" aria-label={t('org.events.move')}>
                <option value="">{t('org.events.move')}</option>
                {props.events.filter((o) => o.id !== e.id && o.status === 'active').map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
              </select>
            ) : null}
            <Button onClick={() => { setActing(''); setEntryStatus(props.guarded, actingOn, 'withdrawn'); }} testid="entry-withdraw">{t('org.events.withdraw')}</Button>
          </div>
          <div class="actions"><Button onClick={() => setActing('')}>{t('head.cancel')}</Button></div>
        </Modal>
      ) : null}
      {declaring ? <DeclarationDialog entry={declaring} guarded={props.guarded} onClose={() => setDeclaring(null)} /> : null}
    </SaveCard>
  );
}

/** An entry's bib as the board shows it after the name, or nothing. */
function bibOf(x: ManageEntry): string {
  const c = competitorOf(x.competitor);
  return c && c.bib ? ' #' + c.bib : '';
}

function DeclarationDialog(props: { entry: ManageEntry; guarded: Guarded; onClose: () => void }) {
  const x = props.entry;
  const [texts, setTexts] = useState<string[]>(x.declared && x.declared.length ? x.declared.slice() : ['', '', '', '']);
  return (
    <Modal form onClose={props.onClose} testid="declaration-dialog">
      <h2>{t('org.events.declaration')}: {competitorName(x)}</h2>
      {texts.map((s, i) => <Field key={i} label={t('head.declaration.section', { n: i + 1 })}><input type="text" value={s} onInput={(ev) => setTexts(texts.map((y, j) => (j === i ? ev.currentTarget.value : y)))} data-testid={'decl-' + i} /></Field>)}
      <div class="actions">
        <Button onClick={props.onClose}>{t('head.cancel')}</Button>
        <Button kind="primary" testid="decl-save" onClick={() => { void props.guarded('entry.update', x.id, { id: x.id, declared: texts.every((s) => s === '') ? [] : texts }, { label: t('org.undo.edit', { name: competitorName(x) }), steps: [{ kind: 'entry.update', target: x.id, payload: { id: x.id, declared: x.declared || [] } }] }); props.onClose(); }}>{t('org.setup.save')}</Button>
      </div>
    </Modal>
  );
}
