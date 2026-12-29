// Seats, layouts and judge assignment (task 40; 4.2, 4.3, 4.5, 4.14): seat
// counts per ring, judge names, layouts per ruleset edited and reset to the
// proposal, a device put in a seat now or at the next event, and the per-seat
// scannable codes on screen and printable. The join code is a setting, and the
// devices standing by are on each ring's card of the operations view.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t, textOr } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button, Modal, seatLabel } from '../../../shared/ui';
import type { HealthStatus, Layout, ManageRing } from '../../../shared/orgtypes';
import type { Seat } from '../../../shared/types';
import { command, deviceLabel, discardCards, leave, picture, send, state, unsaved } from '../org';
import { ReleaseSeat, SeatAssign } from '../assign';
import { outcome, SaveCard, Setting, together, useCard } from '../setting';
import type { CardField } from '../setting';
import { useScrollTo } from '../address';

/** `part` is the key of the ring the address names (`#rings/ring-1`), whose seats are brought into view. */
export function RingsPage(props: { part?: string }) {
  const s = useStore(state);
  useScrollTo(props.part ? 'seats-' + props.part : '');
  const m = s.manage!;
  const ops = s.ops!;
  const unsavedCards = Object.keys(useStore(unsaved));
  // One retired meanwhile stays while something in it is not saved (20.19).
  const rings = (m.rings || []).filter((r) => r.status === 'active' || unsavedCards.some((id) => id === ringCard(r.id) || id.startsWith(layoutCards(r.id))));
  const devices = m.devices || [];
  const [printing, setPrinting] = useState<ManageRing | null>(null);
  const [shown, setShown] = useState<{ ring: ManageRing; seat: Seat } | null>(null);
  const joinCode = String((m.competition && m.competition.settings.join_code) || '');
  const health = (device: string) => (ops.health || []).find((h) => h.device === device);
  // What the choice of a device says of each: standing by, or in a seat already.
  const held = new Set(rings.flatMap((r) => (r.seats || []).map((x) => x.device).filter(Boolean)));
  const deviceOptions = (x: Seat) => devices.filter((d) => d.id !== x.device).map((d) => ({ value: d.id, label: d.label + (d.standby ? ' · ' + t('org.rings.standby') : held.has(d.id) ? ' · ' + t('org.rings.seated') : '') }));
  if (printing) return <PrintCodes competition={m.competition ? m.competition.name : ''} ring={printing} joinCode={joinCode} onClose={() => setPrinting(null)} />;
  return (
    <div class="page rings" data-testid="rings">
      {rings.map((r) => <RingSeats key={r.id} ring={r} health={health} deviceOptions={deviceOptions} onPrint={() => leave(null, () => setPrinting(r))} onShow={(seat) => setShown({ ring: r, seat })} />)}
      {shown ? <SeatCode ring={shown.ring} seat={shown.seat} joinCode={joinCode} onClose={() => setShown(null)} /> : null}
    </div>
  );
}

/**
 * The scannable codes of seats (4.7), fetched with the session because they
 * carry the join code (4.14), and fetched again when that changes. All of
 * them or none: `urls` is null until every one is there, so that a sheet is
 * never printed with a code missing.
 */
function useSeatCodes(seats: Seat[], joinCode: string): { urls: string[] | null; error: string; retry: () => void } {
  const [urls, setURLs] = useState<string[] | null>(null);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const ids = seats.map((x) => x.id);
  useEffect(() => {
    let gone = false;
    let made: string[] = [];
    setURLs(null); setError('');
    Promise.all(ids.map((id) => picture('/api/seat-code/' + id))).then((pictures) => {
      if (gone) return;
      made = pictures.map((p) => URL.createObjectURL(p));
      setURLs(made);
    }, (e: Error) => { if (!gone) setError(e.message); });
    return () => { gone = true; made.forEach((u) => URL.revokeObjectURL(u)); };
  }, [ids.join(' '), joinCode, attempt]);
  return { urls, error, retry: () => setAttempt((n) => n + 1) };
}

function CodesError(props: { error: string; retry: () => void }) {
  return <p class="error no-print" data-testid="seat-code-error">{props.error} <Button class="small" onClick={props.retry} testid="seat-code-retry">{t('org.retry')}</Button></p>;
}

/** Every seat code of a ring, to print. */
function PrintCodes(props: { competition: string; ring: ManageRing; joinCode: string; onClose: () => void }) {
  const seats = props.ring.seats || [];
  const { urls, error, retry } = useSeatCodes(seats, props.joinCode);
  return (
    <div class="print-codes" data-testid="print-codes">
      <div class="row-fields no-print"><Button onClick={props.onClose} testid="print-close">{t('org.close')}</Button><Button kind="primary" disabled={!urls} onClick={() => window.print()} testid="print-go">{t('org.rings.print')}</Button></div>
      <h1>{props.competition} · {props.ring.name}</h1>
      {error ? <CodesError error={error} retry={retry} /> : null}
      <div class="codes">
        {urls ? seats.map((x, i) => (
          <figure key={x.id}><img src={urls[i]} alt={seatLabel(x)} /><figcaption>{props.ring.name} · {seatLabel(x)}</figcaption></figure>
        )) : null}
      </div>
    </div>
  );
}

/** One seat's code, to scan from the organizer's screen. */
function SeatCode(props: { ring: ManageRing; seat: Seat; joinCode: string; onClose: () => void }) {
  const { urls, error, retry } = useSeatCodes([props.seat], props.joinCode);
  return (
    <Modal onClose={props.onClose} class="seat-code" testid="seat-code-dialog">
      <h2>{props.ring.name} · {seatLabel(props.seat)}</h2>
      {error ? <CodesError error={error} retry={retry} /> : null}
      <div class="picture">{urls ? <img src={urls[0]} alt={seatLabel(props.seat)} /> : null}</div>
      <div class="actions"><Button onClick={props.onClose} testid="seat-code-close">{t('org.close')}</Button></div>
    </Modal>
  );
}

const ringCard = (ring: string) => 'ring-seats:' + ring;
const layoutCards = (ring: string) => 'layout:' + ring + ':';

/**
 * A ring's card: how many judges sit at it, its timekeeper's seat and the
 * judges' names, saved together (20.19), with its layouts, each a card of its
 * own. A seat that is removed, here or by another organizer, puts back what
 * else is not saved in the ring, since the judges and their positions are no
 * longer those it was entered for.
 */
function RingSeats(props: { ring: ManageRing; health: (device: string) => HealthStatus | undefined; deviceOptions: (x: Seat) => { value: string; label: string }[]; onPrint: () => void; onShow: (x: Seat) => void }) {
  const { ring: r, health } = props;
  const held = useStore(unsaved);
  const seats = r.seats || [];
  const judges = seats.filter((x) => x.kind === 'judge');
  const timekeeper = seats.some((x) => x.kind === 'timekeeper');
  const card = useCard(ringCard(r.id), r.name, {
    judges: { label: t('org.rings.judges'), value: String(judges.length), figure: { min: 0, max: 20, whole: true } },
    timekeeper: { label: t('org.rings.timekeeper'), value: timekeeper },
    ...Object.fromEntries(judges.map((x): [string, CardField] => ['name:' + x.id, { label: seatLabel(x), value: x.judge_name || '' }])),
  }, async (changed, v) => {
    const parts = [];
    const counts = changed.filter((key) => key === 'judges' || key === 'timekeeper');
    if (counts.length) {
      parts.push(outcome(await send('ring.seats', r.id, { ring: r.id, judges: Number(v.judges), timekeeper: v.timekeeper }), counts, t(changed.includes('judges') ? 'org.rings.judges' : 'org.rings.timekeeper')));
      if (Number(v.judges) < judges.length || (timekeeper && !v.timekeeper)) return together(parts);
    }
    for (const x of judges) {
      const key = 'name:' + x.id;
      if (changed.includes(key)) parts.push(outcome(await send('seat.name', x.id, { seat: x.id, name: v[key] }), [key], seatLabel(x)));
    }
    return together(parts);
  });
  const before = useRef<string[]>([]);
  useLayoutEffect(() => {
    const now = seats.map((x) => x.id);
    if (before.current.some((id) => !now.includes(id))) {
      card.discard();
      discardCards(Object.keys(unsaved.get()).filter((id) => id.startsWith(layoutCards(r.id))));
    }
    before.current = now;
  }, [r.seats]);
  // A layout the ring no longer needs stays while its card is unsaved.
  const known = useRef(new Map<string, Layout>());
  const cardOf = (l: Layout) => layoutCards(r.id) + l.ruleset.id + '/' + l.ruleset.version;
  const needed = new Map((r.layouts || []).map((l): [string, Layout] => [cardOf(l), l]));
  known.current.forEach((l, id) => { if (held[id] && !needed.has(id)) needed.set(id, l); });
  known.current = needed;
  return (
    <SaveCard card={card} testid={'seats-' + r.key} id={'seats-' + r.key} head={<>
      <Setting card={card} name="judges" testid="judge-count" inline />
      <Setting card={card} name="timekeeper" testid="timekeeper-seat" />
      <Button onClick={props.onPrint} testid="seat-codes">{t('org.rings.codes')}</Button>
    </>}>
      <table class="board" data-testid="seat-table">
        <thead><tr><th>{t('org.rings.seat')}</th><th>{t('org.rings.judge_name')}</th><th>{t('org.rings.device')}</th><th>{t('org.rings.health')}</th><th /></tr></thead>
        <tbody>
          {seats.map((x) => (
            <tr key={x.id} data-testid={'seat-row-' + x.id}>
              <td>{seatLabel(x)} <Button class="small" onClick={() => props.onShow(x)} testid="seat-code">{t('org.rings.code')}</Button></td>
              <td>{x.kind === 'judge' ? <input type="text" value={String(card.value('name:' + x.id))} onInput={(e) => card.set('name:' + x.id, e.currentTarget.value)} data-testid="judge-name" placeholder={t('org.rings.judge_name')} /> : null}</td>
              <td>{x.device ? <span data-testid="seat-device">{deviceLabel(x.device)} <small class="muted">{x.device.slice(0, 6)}</small></span> : <span class="muted">{t('org.rings.free')}</span>}</td>
              <td>{x.device && health(x.device) ? <span class={'rating ' + health(x.device)!.rating}>{health(x.device)!.connected ? textOr('org.rating.' + health(x.device)!.rating, health(x.device)!.rating) : t('head.disconnected')}</span> : null}</td>
              <td>
                <SeatAssign seat={x.id} placeholder={t('org.rings.assign')} options={props.deviceOptions(x)} testids={{ choice: 'assign-device', when: 'assign-when', go: 'assign-go' }} />
                {x.device ? <ReleaseSeat seat={x.id} testid="seat-release" /> : null}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <h3>{t('org.rings.layouts')}</h3>
      {[...needed].map(([id, l]) => <LayoutCard key={id} id={id} ring={r} judges={judges} layout={l} />)}
      {needed.size === 0 ? <p class="muted">{t('org.rings.layouts.none')}</p> : null}
    </SaveCard>
  );
}

/** Which judge sits at which position under one ruleset (4.3), saved whole. */
function LayoutCard(props: { id: string; ring: ManageRing; judges: Seat[]; layout: Layout }) {
  const { ring: r, layout: l, judges } = props;
  const name = `${l.ruleset.id} v${l.ruleset.version}`;
  const panels = Object.keys(l.sizes || {});
  const positions = panels.flatMap((p) => judges.map((_, i) => p + (i + 1)));
  const card = useCard(props.id, r.name + ' · ' + name, Object.fromEntries(judges.map((j): [string, CardField] => {
    const a = l.assignments[String(j.number)];
    const now = a && a.panel ? a.panel + a.position : '';
    // A position beyond the judges there are now is still shown as it is.
    const choices = now && !positions.includes(now) ? positions.concat(now) : positions;
    return [String(j.number), { label: seatLabel(j), value: now, options: [{ value: '', label: t('shell.standby') }].concat(choices.map((p) => ({ value: p, label: p }))) }];
  })), async (changed, v) => {
    const assignments: Record<string, { panel?: string; position?: number }> = {};
    for (const n of Object.keys(v)) {
      const m = /^([A-Za-z]+)(\d+)$/.exec(String(v[n]));
      assignments[n] = m ? { panel: m[1], position: Number(m[2]) } : {};
    }
    return outcome(await send('layout.set', r.id, { ring: r.id, ruleset: l.ruleset, assignments }), changed);
  });
  return (
    <SaveCard card={card} testid={'layout-' + l.ruleset.id} class={`layout ${l.valid ? '' : 'invalid'}`} title={null}>
      <div class="row-fields">
        <strong>{name}</strong>
        <small class="muted">{l.edited ? t('org.rings.layout.edited') : t('org.rings.layout.proposed')} · {panels.map((p) => `${p}: ${l.sizes[p]}`).join(', ')}</small>
        {!l.valid ? <span class="bad" data-testid="layout-invalid">{(l.problems || []).join('; ')}</span> : <span class="ok">{t('org.rings.layout.valid')}</span>}
        {l.edited ? <Button disabled={card.changed.length > 0} onClick={() => void command('layout.reset', r.id, { ring: r.id, ruleset: l.ruleset })} testid="layout-reset">{t('org.rings.layout.reset')}</Button> : null}
      </div>
      <div class="assignments">
        {judges.map((j) => <Setting key={j.id} card={card} name={String(j.number)} testid={'assign-' + j.number} inline />)}
      </div>
    </SaveCard>
  );
}
