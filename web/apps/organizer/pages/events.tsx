// Events, rings and entries (39.1, 39.2, 38; Requirement 13): rings created,
// renamed, reordered and retired; events created, renamed, reordered, moved
// between rings with the layout check, retired, given a ruleset version
// (guarded when routines have inputs, 3.6) and the pairing switch (23.14);
// entries added, moved, reordered, withdrawn and reinstated, their
// declarations corrected (9.5); split and merge as create plus move
// (design §7). Every change is live and the current routine is guarded
// (13.3, 13.4); the last change can be undone (13.9). The rulesets the
// events are given stand under the board (3.3–3.6). The address can name an
// event by its key (`#events/adv-cq`), which opens its card (20.14).
import type { ComponentChildren } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useDraft, useStore } from '../../../shared/store';
import { Button, Confirm, Modal } from '../../../shared/ui';
import type { CompetitorRecord, ManageEntry, ManageEvent, ManageRing } from '../../../shared/orgtypes';
import { rejection } from '../../../sync/sync';
import type { Answer } from '../../../sync/sync';
import { command, competitorName, competitorOf, enter, labelCategories, newID, showError, slug, state } from '../org';
import { useScrollTo } from '../address';
import { CompetitorChoice } from '../choice';
import { Rulesets } from './rulesets';

type Pending = { text: string; yes: string; run: (confirm: string) => Promise<unknown>; cancel: () => void; options?: { label: string; confirm: string }[] };

/**
 * `part` is what the address names after the page: an event's key, whose card
 * is opened and brought into view, or `rulesets` for the part under the board.
 */
export function EventsPage(props: { part?: string }) {
  const s = useStore(state);
  const m = s.manage!;
  const rings = (m.rings || []);
  const events = (m.events || []);
  const [pending, setPending] = useState<Pending | null>(null);
  const [newRing, setNewRing] = useState('');
  const [newEvent, setNewEvent] = useState<{ ring: string; name: string; ruleset: string; style: string } | null>(null);
  const named = props.part && props.part !== 'rulesets' ? events.find((e) => e.key === props.part) : undefined;
  // The event whose edit card is open; the card sits under its row.
  const [selected, setSelected] = useState(named ? named.id : '');
  const [showRetired, setShowRetired] = useState(!!named && named.status !== 'active');
  // Another event named while the page is open is opened as the first was.
  useEffect(() => { if (named) { setSelected(named.id); if (named.status !== 'active') setShowRetired(true); } }, [named && named.id]);
  useScrollTo(props.part === 'rulesets' ? 'rulesets' : named ? 'event-' + named.key : '');

  // A command that may need one confirmation (5.4-style, 13.4, 13.6, 3.6).
  // It answers once the organizer has: with the confirmed command's answer, or
  // with the question itself when they cancelled. `agreed` collects what was
  // confirmed, by the field the question is about, so that one of many like
  // commands asks for all of them.
  const guarded: Guarded = async (kind, target, payload, undo, agreed) => {
    const a = await command(kind, target, payload, undo);
    if (a.code !== 'needs-confirmation') return a;
    const about = a.field || '';
    if (agreed && agreed.has(about)) return command(kind, target, { ...payload, confirm: 'confirmed' }, undo);
    return new Promise<Answer>((resolve) => {
      const options = a.field === 'ruleset' && String(a.message).includes('keep') ? [{ label: t('org.events.ruleset.keep'), confirm: 'keep' }, { label: t('org.events.ruleset.discard'), confirm: 'discard' }]
        : a.field === 'ruleset' ? [{ label: t('org.events.ruleset.discard'), confirm: 'discard' }] : undefined;
      setPending({ text: a.message || '', yes: t('head.confirm'), options, cancel: () => resolve(a),
        run: async (confirm) => { if (agreed) agreed.add(about); resolve(await command(kind, target, { ...payload, confirm }, undo)); } });
    });
  };
  // One step: "confirmed", or for a ruleset change the chosen handling of
  // the inputs, "keep" or "discard" (3.6).
  const confirmWith = async (confirm: string) => {
    const p = pending!; setPending(null);
    await p.run(confirm);
  };

  const ringEvents = (ring: string) => events.filter((e) => e.ring === ring && (showRetired || e.status === 'active'));

  return (
    <div class="page events" data-testid="events">
      <section class="card">
        <div class="row-fields">
          <h2>{t('org.events.rings')}</h2>
          <input type="text" placeholder={t('org.events.ring.new')} value={newRing} onInput={(e) => setNewRing((e.target as HTMLInputElement).value)} data-testid="ring-new-name" />
          <Button kind="primary" disabled={!newRing.trim()} onClick={() => { const id = newID('r'); void command('ring.create', id, { id, key: slug(newRing), name: newRing.trim() }); setNewRing(''); }} testid="ring-create">{t('org.events.ring.create')}</Button>
          <label><input type="checkbox" checked={showRetired} onChange={(e) => setShowRetired((e.target as HTMLInputElement).checked)} /> {t('org.roster.retired')}</label>
          <a href="#rulesets" data-testid="to-rulesets">{t('org.rulesets.title')}</a>
        </div>
        {rings.filter((r) => showRetired || r.status === 'active').map((r, i, all) => (
          <RingBlock key={r.id} ring={r} events={ringEvents(r.id)} allRings={rings} rulesets={m.rulesets || []} first={i === 0} last={i === all.length - 1}
            prev={i > 0 ? all[i - 1] : null} next={i < all.length - 1 ? all[i + 1] : null}
            onNewEvent={() => setNewEvent({ ring: r.id, name: '', ruleset: m.rulesets && m.rulesets[0] ? m.rulesets[0].id + '/' + m.rulesets[0].version : '', style: '' })}
            selected={selected} onSelect={(e) => setSelected(selected === e.id ? '' : e.id)} guarded={guarded}
            detail={(e) => <EventDetail key={e.id} event={e} rings={rings} rulesets={m.rulesets || []} labels={m.labels} competitors={m.competitors || []} events={events} guarded={guarded} onClose={() => setSelected('')} />} />
        ))}
      </section>
      <Rulesets />
      {newEvent ? (
        <Modal form onClose={() => setNewEvent(null)} testid="event-form">
          <h2>{t('org.events.event.new')}</h2>
          <label class="field"><span>{t('org.events.event.name')}</span><input type="text" value={newEvent.name} onInput={(e) => setNewEvent({ ...newEvent, name: (e.target as HTMLInputElement).value })} data-testid="event-name" /></label>
          <label class="field"><span>{t('org.events.event.ruleset')}</span>
            <select value={newEvent.ruleset} onChange={(e) => setNewEvent({ ...newEvent, ruleset: (e.target as HTMLSelectElement).value })} data-testid="event-ruleset">
              {(m.rulesets || []).map((r) => <option key={r.id + r.version} value={r.id + '/' + r.version}>{r.name} v{r.version}</option>)}
            </select></label>
          <label class="field"><span>{t('org.events.event.style')}</span><input type="text" value={newEvent.style} onInput={(e) => setNewEvent({ ...newEvent, style: (e.target as HTMLInputElement).value })} data-testid="event-style" /></label>
          <div class="actions">
            <Button onClick={() => setNewEvent(null)}>{t('head.cancel')}</Button>
            <Button kind="primary" disabled={!newEvent.name.trim()} testid="event-create" onClick={() => {
              const [rid, rv] = newEvent.ruleset.split('/');
              const id = newID('e');
              void command('event.create', id, { id, key: slug(newEvent.name), name: newEvent.name.trim(), ring: newEvent.ring, ruleset: { id: rid, version: Number(rv) }, style: newEvent.style.trim(), labels: {} });
              setNewEvent(null);
            }}>{t('org.events.event.create')}</Button>
          </div>
        </Modal>
      ) : null}
      {pending ? (
        <Confirm text={pending.text} yes={pending.options ? pending.options[pending.options.length - 1].label : pending.yes} danger testid="guard-confirm" onNo={() => { pending.cancel(); setPending(null); }}
          onYes={() => void confirmWith(pending.options ? pending.options[pending.options.length - 1].confirm : 'confirmed')}>
          {pending.options && pending.options.length > 1 ? <div class="actions">{pending.options.slice(0, -1).map((o) => <Button key={o.confirm} kind="danger" onClick={() => void confirmWith(o.confirm)} testid={'confirm-' + o.confirm}>{o.label}</Button>)}</div> : null}
        </Confirm>
      ) : null}
    </div>
  );
}

type Guarded = (kind: string, target: string, payload: Record<string, unknown>, undo?: { label: string; kind: string; target: string; payload: unknown }, agreed?: Set<string>) => Promise<Answer>;

function RingBlock(props: { ring: ManageRing; events: ManageEvent[]; allRings: ManageRing[]; rulesets: { id: string; version: number; name: string }[]; first: boolean; last: boolean; prev: ManageRing | null; next: ManageRing | null; onNewEvent: () => void; selected: string; onSelect: (e: ManageEvent) => void; detail: (e: ManageEvent) => ComponentChildren; guarded: Guarded }) {
  const r = props.ring;
  const [name, setName] = useDraft(r.name);
  const rename = () => void command('ring.update', r.id, { id: r.id, name }, { label: t('org.undo.rename', { name: r.name }), kind: 'ring.update', target: r.id, payload: { id: r.id, name: r.name } });
  const move = (place: Record<string, string>) => void command('ring.update', r.id, { id: r.id, place });
  const retire = () => void props.guarded('ring.update', r.id, { id: r.id, status: 'retired' }, { label: t('org.undo.retire', { name: r.name }), kind: 'ring.update', target: r.id, payload: { id: r.id, status: 'active' } });
  return (
    <div class={`ring-block ${r.status !== 'active' ? 'retired' : ''}`} data-testid={'ring-' + r.key}>
      <div class="row-fields">
        <input type="text" value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} data-testid="ring-name" />
        {name !== r.name ? <Button onClick={rename} testid="ring-rename">{t('org.setup.save')}</Button> : null}
        <small class="muted">{r.key} · {r.status}</small>
        {/* A row that can be moved has both arrows, so that they keep their places down the list; the one with nowhere to go is disabled (20.21). */}
        <Button disabled={props.first || !props.prev} onClick={() => move({ before: props.prev!.id })} testid="ring-up">↑</Button>
        <Button disabled={props.last || !props.next} onClick={() => move({ after: props.next!.id })} testid="ring-down">↓</Button>
        {r.status === 'active' ? <Button onClick={retire} testid="ring-retire">{t('org.events.retire')}</Button> : <Button onClick={() => void command('ring.update', r.id, { id: r.id, status: 'active' })}>{t('org.events.reinstate')}</Button>}
        {r.status === 'active' ? <Button kind="primary" onClick={props.onNewEvent} testid="event-new">{t('org.events.event.new')}</Button> : null}
      </div>
      <table class="board">
        <tbody>
          {props.events.map((e, i) => [
            <tr key={e.id} data-testid={'event-' + e.key} id={'event-' + e.key} class={`${e.status !== 'active' ? 'retired' : ''} ${props.selected === e.id ? 'open' : ''}`}>
              <td><a href="#events" onClick={(ev) => { ev.preventDefault(); props.onSelect(e); }} data-testid="event-open">{e.name}</a> {e.status !== 'active' ? <small class="muted">({e.status})</small> : null}</td>
              <td class="muted">{e.ruleset.id} v{e.ruleset.version}{e.style ? ' · ' + e.style : ''}</td>
              <td class="muted">{(e.entries || []).filter((x) => x.status === 'active').length} {t('org.events.entries')}{e.layout && !e.layout.valid ? <span class="bad"> · <a href={'#rings/' + r.key} class="bad" data-testid="to-seats">{t('org.events.layout.invalid')}</a></span> : null}</td>
              <td>
                <Button disabled={i === 0} onClick={() => void props.guarded('event.update', e.id, { id: e.id, place: { before: props.events[i - 1].id } })} testid="event-up">↑</Button>
                <Button disabled={i === props.events.length - 1} onClick={() => void props.guarded('event.update', e.id, { id: e.id, place: { after: props.events[i + 1].id } })} testid="event-down">↓</Button>
              </td>
            </tr>,
            props.selected === e.id ? <tr key={e.id + '/detail'} class="event-detail-row"><td colSpan={4}>{props.detail(e)}</td></tr> : null,
          ])}
        </tbody>
      </table>
    </div>
  );
}

function EventDetail(props: { event: ManageEvent; rings: ManageRing[]; rulesets: { id: string; version: number; name: string; pairing: boolean }[]; labels: Record<string, string[]>; competitors: CompetitorRecord[]; events: ManageEvent[]; guarded: Guarded; onClose: () => void }) {
  const e = props.event;
  const [name, setName] = useDraft(e.name);
  const [style, setStyle] = useDraft(e.style || '');
  const [addCompetitor, setAddCompetitor] = useState('');
  const [declaring, setDeclaring] = useState<ManageEntry | null>(null);
  const [split, setSplit] = useState<{ name: string; entries: Set<string> } | null>(null);
  const [mergeInto, setMergeInto] = useState('');
  const entries = (e.entries || []);
  const active = entries.filter((x) => x.status === 'active');
  const rs = props.rulesets.find((r) => r.id === e.ruleset.id && r.version === e.ruleset.version);
  const ring = props.rings.find((r) => r.id === e.ring);
  const update = (payload: Record<string, unknown>, undo?: Record<string, unknown>, label?: string) =>
    props.guarded('event.update', e.id, { id: e.id, ...payload }, undo ? { label: label || t('org.undo.edit', { name: e.name }), kind: 'event.update', target: e.id, payload: { id: e.id, ...undo } } : undefined);
  const entryUpdate = (x: ManageEntry, payload: Record<string, unknown>, undo?: Record<string, unknown>, label?: string) =>
    props.guarded('entry.update', x.id, { id: x.id, ...payload }, undo ? { label: label || t('org.undo.edit', { name: competitorName(x) }), kind: 'entry.update', target: x.id, payload: { id: x.id, ...undo } } : undefined);
  // Moves entries to another event in order, and stops at the first that does not move, saying why
  // and how far it got. A confirmation is asked once for all the entries it is true of.
  const moveAll = async (list: ManageEntry[], event: string): Promise<boolean> => {
    const agreed = new Set<string>();
    for (const [n, x] of list.entries()) {
      const a = await props.guarded('entry.update', x.id, { id: x.id, event }, undefined, agreed);
      if (a.accepted) continue;
      const why = a.code === 'needs-confirmation' ? '' : competitorName(x) + ': ' + rejection(a);
      showError([why, n ? t('org.events.move_stopped', { n, total: list.length }) : ''].filter(Boolean).join(' '));
      return false;
    }
    return true;
  };
  // An entry moved straight to a place in the order (13.2, 20.17): before the entry that stands there when
  // it moves up, after it when it moves down. Undone, it goes back behind the entry it followed.
  const moveTo = (x: ManageEntry, i: number, j: number) => {
    if (j === i || j < 0 || j >= entries.length) return;
    const back = i > 0 ? { after: entries[i - 1].id } : { before: entries[1].id };
    void entryUpdate(x, { place: j < i ? { before: entries[j].id } : { after: entries[j].id } }, { place: back }, t('org.undo.move', { name: competitorName(x) }));
  };
  const doSplit = async () => {
    if (!split || !split.name.trim() || !split.entries.size) return;
    const a = await command('event.create', '', { key: slug(split.name), name: split.name.trim(), ring: e.ring, ruleset: e.ruleset, style: e.style || '', labels: e.labels || {}, place: { after: e.id } });
    // The server assigns the identifier and answers with it as the target.
    const id = a.accepted && a.details ? (a.details as { target?: string }).target || '' : '';
    if (!id) return;
    setSplit(null);
    await moveAll(entries.filter((x) => split.entries.has(x.id)), id);
  };
  const doMerge = async () => {
    const into = props.events.find((o) => o.id === mergeInto);
    if (!into) return;
    // A competitor has one entry in an event, so these could not move: nothing is moved before it is settled.
    const there = new Set((into.entries || []).map((x) => x.competitor));
    const both = active.filter((x) => there.has(x.competitor));
    if (both.length) { showError(t('org.events.merge_both', { event: into.name, names: both.map((x) => competitorName(x)).join(', ') })); return; }
    if (!(await moveAll(active, into.id))) return;
    const a = await props.guarded('event.update', e.id, { id: e.id, status: 'retired' });
    if (!a.accepted) return;
    setMergeInto('');
    props.onClose();
  };
  return (
    <section class="card event-detail" data-testid={'event-detail-' + e.key}>
      <div class="row-fields">
        <h2>{e.name}</h2><small class="muted">{e.key} · {e.ring_name} · {e.status}</small>
        <span class="spacer" />
        <Button onClick={props.onClose}>{t('org.close')}</Button>
      </div>
      <div class="form-grid">
        <label class="field"><span>{t('org.events.event.name')}</span><input type="text" value={name} onInput={(ev) => setName((ev.target as HTMLInputElement).value)} data-testid="detail-name" /></label>
        <label class="field"><span>{t('org.events.event.style')}</span><input type="text" value={style} onInput={(ev) => setStyle((ev.target as HTMLInputElement).value)} data-testid="detail-style" /></label>
        <Button disabled={name === e.name && style === (e.style || '')} onClick={() => void update({ name, style }, { name: e.name, style: e.style || '' }, t('org.undo.rename', { name: e.name }))} testid="detail-save">{t('org.setup.save')}</Button>
        <label class="field"><span>{t('org.events.event.ring')}</span>
          <select value={e.ring} onChange={(ev) => void update({ ring: (ev.target as HTMLSelectElement).value }, { ring: e.ring }, t('org.undo.move', { name: e.name }))} data-testid="detail-ring">
            {props.rings.filter((r) => r.status === 'active').map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
          </select></label>
        <label class="field"><span>{t('org.events.event.ruleset')}</span>
          <select value={e.ruleset.id + '/' + e.ruleset.version} onChange={(ev) => { const [id, v] = (ev.target as HTMLSelectElement).value.split('/'); void update({ ruleset: { id, version: Number(v) } }); }} data-testid="detail-ruleset">
            {props.rulesets.map((r) => <option key={r.id + r.version} value={r.id + '/' + r.version}>{r.name} v{r.version}</option>)}
          </select></label>
        {rs && rs.pairing ? <label><input type="checkbox" checked={e.pairing_allowed} onChange={(ev) => void update({ pairing_allowed: (ev.target as HTMLInputElement).checked }, { pairing_allowed: e.pairing_allowed })} data-testid="detail-pairing" /> {t('org.events.pairing')}</label> : null}
        {labelCategories.map(({ key: cat, field }) => (
          <label class="field" key={cat}><span>{t('org.label.' + field)}</span>
            <select value={(e.labels || {})[cat] || ''} onChange={(ev) => { const labels = { ...(e.labels || {}) }; const v = (ev.target as HTMLSelectElement).value; if (v) labels[cat] = v; else delete labels[cat]; void update({ labels }, { labels: e.labels || {} }); }} data-testid={'detail-label-' + field}>
              <option value="">—</option>{(props.labels[cat] || []).map((l) => <option key={l} value={l}>{l}</option>)}
            </select></label>
        ))}
      </div>
      {e.layout && !e.layout.valid ? <p class="bad" data-testid="layout-problem">{t('org.events.layout.invalid')}: {(e.layout.problems || []).join('; ')} {ring ? <a href={'#rings/' + ring.key} data-testid="layout-seats">{t('org.events.layout.seats', { ring: ring.name })}</a> : null}</p> : null}
      <h3>{t('org.events.entries')} ({active.length})</h3>
      <table class="board" data-testid="entries">
        <tbody>
          {entries.map((x, i) => (
            <tr key={x.id} data-testid={'entry-' + x.key} class={`${x.status !== 'active' ? 'retired' : ''} ${x.current ? 'current' : ''}`} data-state={x.state}>
              <td>{x.status === 'active' && entries.length > 1 ? (
                <select class="place" value={String(i)} onChange={(ev) => moveTo(x, i, Number((ev.target as HTMLSelectElement).value))} data-testid="entry-place" aria-label={t('org.events.place')} title={t('org.events.place')}>
                  {entries.map((_, j) => <option key={j} value={String(j)}>{j + 1}</option>)}
                </select>
              ) : i + 1}</td>
              <td>{competitorName(x)}{bibOf(x)} {x.current ? <strong class="warn">· {t('org.events.on_floor')}</strong> : null}</td>
              <td class="muted">{x.status !== 'active' ? x.status : x.state}{x.result ? ' ' + x.result : ''}{x.has_inputs && x.state !== 'published' ? ' · ' + t('org.events.has_inputs') : ''}</td>
              <td class="muted">{x.declared ? x.declared.join(' | ') : ''}</td>
              <td>
                {x.status === 'active' ? <Button disabled={i === 0} onClick={() => void entryUpdate(x, { place: { before: entries[i - 1].id } })} testid="entry-up">↑</Button> : null}
                {x.status === 'active' ? <Button disabled={i === entries.length - 1} onClick={() => void entryUpdate(x, { place: { after: entries[i + 1].id } })} testid="entry-down">↓</Button> : null}
                {x.status === 'active' ? <Button onClick={() => void entryUpdate(x, { status: 'withdrawn' }, { status: 'active' }, t('org.undo.withdraw', { name: competitorName(x) }))} testid="entry-withdraw">{t('org.events.withdraw')}</Button>
                  : <Button onClick={() => void entryUpdate(x, { status: 'active' }, { status: 'withdrawn' })} testid="entry-reinstate">{t('org.events.reinstate')}</Button>}
                {x.status === 'active' ? (
                  <select value="" onChange={(ev) => { const to = (ev.target as HTMLSelectElement).value; if (to) void entryUpdate(x, { event: to }, { event: e.id }, t('org.undo.move', { name: competitorName(x) })); }} data-testid="entry-move" aria-label={t('org.events.move')}>
                    <option value="">{t('org.events.move')}</option>
                    {props.events.filter((o) => o.id !== e.id && o.status === 'active').map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
                  </select>
                ) : null}
                {x.state !== 'published' ? <Button onClick={() => setDeclaring(x)} testid="entry-declare">{t('org.events.declaration')}</Button> : null}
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
        <select value={mergeInto} onChange={(ev) => setMergeInto((ev.target as HTMLSelectElement).value)} data-testid="event-merge-into">
          <option value="">{t('org.events.merge_into')}</option>
          {props.events.filter((o) => o.id !== e.id && o.status === 'active' && o.ruleset.id === e.ruleset.id && o.ruleset.version === e.ruleset.version).map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
        </select>
        <Button disabled={!mergeInto} onClick={() => void doMerge()} testid="event-merge">{t('org.events.merge')}</Button>
        {e.status === 'active' ? <Button onClick={() => void update({ status: 'retired' })} testid="event-retire">{t('org.events.retire')}</Button> : <Button onClick={() => void update({ status: 'active' })}>{t('org.events.reinstate')}</Button>}
      </div>
      {split ? (
        <Modal form onClose={() => setSplit(null)} testid="split-dialog">
          <h2>{t('org.events.split.title')}</h2>
          <p class="muted">{t('org.events.split.text')}</p>
          <label class="field"><span>{t('org.events.event.name')}</span><input type="text" value={split.name} onInput={(ev) => setSplit({ ...split, name: (ev.target as HTMLInputElement).value })} data-testid="split-name" /></label>
          {active.map((x) => <label key={x.id} class="check"><input type="checkbox" checked={split.entries.has(x.id)} onChange={(ev) => { const set = new Set(split.entries); if ((ev.target as HTMLInputElement).checked) set.add(x.id); else set.delete(x.id); setSplit({ ...split, entries: set }); }} data-testid={'split-' + x.key} /> {competitorName(x)}</label>)}
          <div class="actions"><Button onClick={() => setSplit(null)}>{t('head.cancel')}</Button><Button kind="primary" disabled={!split.entries.size || !split.name.trim()} onClick={() => void doSplit()} testid="split-go">{t('org.events.split')}</Button></div>
        </Modal>
      ) : null}
      {declaring ? <DeclarationDialog entry={declaring} guarded={props.guarded} onClose={() => setDeclaring(null)} /> : null}
    </section>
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
      {texts.map((s, i) => <label class="field" key={i}><span>{t('head.declaration.section', { n: i + 1 })}</span><input type="text" value={s} onInput={(ev) => setTexts(texts.map((y, j) => (j === i ? (ev.target as HTMLInputElement).value : y)))} data-testid={'decl-' + i} /></label>)}
      <div class="actions">
        <Button onClick={props.onClose}>{t('head.cancel')}</Button>
        <Button kind="primary" testid="decl-save" onClick={() => { void props.guarded('entry.update', x.id, { id: x.id, declared: texts.every((s) => s === '') ? [] : texts }, { label: t('org.undo.edit', { name: competitorName(x) }), kind: 'entry.update', target: x.id, payload: { id: x.id, declared: x.declared || [] } }); props.onClose(); }}>{t('org.setup.save')}</Button>
      </div>
    </Modal>
  );
}
