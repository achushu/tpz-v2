// The join screen (4.7): open the address, choose the ring, choose the seat
// (each judge seat named with its panel position for the ring's event),
// enter the join code if one is set. A seat code's URL carries ring, seat
// and code, so a scanned device takes its seat with one tap. A backup device
// taking a held seat confirms once here (4.9); the device may also stand by
// for a ring (4.10).
import { useEffect, useState } from 'preact/hooks';
import { t } from './i18n';
import { Button, Confirm, LanguageSwitch } from './ui';
import type { JoinInfo, JoinRing, JoinSeat } from './types';
import { sync } from './device';

export function Join(props: { info: JoinInfo | null; standby?: string | null; onStandby?: () => void; ring?: string | null }) {
  const params = new URLSearchParams(location.search);
  // The ring in the address, or the one of the seat this device just left.
  const [ringID, setRing] = useState<string>(params.get('ring') || props.ring || '');
  const [code, setCode] = useState<string>(params.get('code') || '');
  const [pending, setPending] = useState<JoinSeat | null>(null);
  const [error, setError] = useState<string>('');
  const [busy, setBusy] = useState(false);
  const info = props.info;
  const ring: JoinRing | undefined = info ? info.rings.find((r) => r.id === ringID) : undefined;

  const claim = async (seat: JoinSeat, confirm: boolean) => {
    setBusy(true); setError('');
    const payload: Record<string, unknown> = { seat: seat.id };
    if (code) payload.code = code;
    if (confirm) payload.confirm = 'confirmed';
    const a = await sync().command('seat.claim', seat.id, payload);
    setBusy(false);
    if (a.accepted) { history.replaceState(null, '', location.pathname); return; }
    if (a.code === 'needs-confirmation') { setPending(seat); return; }
    setError(a.message || a.code || 'rejected');
  };

  // One scan, one tap: a seat named in the URL is claimed at once (4.7).
  const seatParam = params.get('seat');
  useEffect(() => {
    if (!info || !seatParam || !ring) return;
    const seat = ring.seats.find((s) => s.id === seatParam);
    if (seat && !busy && !pending && !error) void claim(seat, false);
  }, [info ? 1 : 0, ringID]);

  if (!info) return <main class="centered join" data-testid="join"><p>{t('join.opening')}</p></main>;
  if (!info.rings.length) return <main class="centered join" data-testid="join"><p>{t('join.nothing')}</p></main>;
  return (
    <main class="join" data-testid="join">
      <header class="join-head">
        <h1>{t('join.title')}</h1>
        <span class="muted">{t('join.competition')}: {info.competition}</span>
        <LanguageSwitch />
      </header>
      {props.standby ? <p class="standby-note" data-testid="standby-note">{t('join.standby.now', { ring: ringName(info, props.standby) })}</p> : null}
      {!ring ? (
        <section>
          <h2>{t('join.ring')}</h2>
          <div class="choices">
            {info.rings.map((r) => <Button key={r.id} kind="big" onClick={() => setRing(r.id)} testid={'ring-' + r.id}>{r.name}</Button>)}
          </div>
        </section>
      ) : (
        <section>
          <h2>{ring.name} — {t('join.seat')}</h2>
          {info.join_code_required ? (
            <label class="field">
              <span>{t('join.code')}</span>
              <input type="text" value={code} onInput={(e) => setCode((e.target as HTMLInputElement).value)} inputMode="numeric" data-testid="join-code" />
              <small>{t('join.code.required')}</small>
            </label>
          ) : null}
          <div class="choices seats">
            {ring.seats.map((s) => (
              <Button key={s.id} kind="big" disabled={busy} onClick={() => void claim(s, false)} testid={'seat-' + s.id} class={s.held ? 'held' : 'free'}>
                <span class="seat-label">{s.label}</span>
                {s.position ? <span class="seat-position" data-testid={'seat-position-' + s.id}>{s.position === 'standby' ? t('shell.standby') : s.position}</span> : null}
                <small>{s.held ? t('join.held') : t('join.free')}</small>
              </Button>
            ))}
          </div>
          {props.onStandby && !props.standby ? <Button onClick={props.onStandby} testid="standby">{t('join.standby')}</Button> : null}
          {error ? <p class="error" data-testid="join-error">{t('join.rejected', { reason: error })}</p> : null}
          {info.rings.length > 1 ? <Button onClick={() => setRing('')}>{t('join.back')}</Button> : null}
        </section>
      )}
      {pending ? (
        <Confirm text={t('join.confirm.takeover', { seat: pending.label })} yes={t('join.confirm.yes')} no={t('join.confirm.no')} danger
          onYes={() => { const s = pending; setPending(null); void claim(s, true); }} onNo={() => setPending(null)} testid="takeover" />
      ) : null}
    </main>
  );
}

function ringName(info: JoinInfo, id: string): string {
  const r = info.rings.find((x) => x.id === id);
  return r ? r.name : id;
}
