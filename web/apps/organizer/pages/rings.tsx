// Seats, layouts and judge assignment (task 40; 4.2, 4.3, 4.5, 4.14): seat
// counts per ring, judge names, layouts per ruleset edited and reset to the
// proposal, devices moved between seats and rings now or at the next event,
// the join code, and the per-seat scannable codes on screen and printable.
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button } from '../../../shared/ui';
import type { Layout, ManageRing } from '../../../shared/orgtypes';
import type { Seat } from '../../../shared/types';
import { command, state } from '../org';

export function RingsPage() {
  const s = useStore(state);
  const m = s.manage!;
  const ops = s.ops!;
  const rings = (m.rings || []).filter((r) => r.status === 'active');
  const devices = m.devices || [];
  const [printing, setPrinting] = useState<ManageRing | null>(null);
  const seatLabel = (x: Seat) => x.kind === 'head' ? t('org.seat.head') : x.kind === 'timekeeper' ? t('org.seat.timekeeper') : t('org.seat.judge', { n: x.number || 0 });
  const health = (device: string) => (ops.health || []).find((h) => h.device === device);
  const deviceLabel = (id: string) => { const d = devices.find((x) => x.id === id); return d ? d.label : id; };
  if (printing) {
    return (
      <div class="print-codes" data-testid="print-codes">
        <div class="row-fields no-print"><Button onClick={() => setPrinting(null)}>{t('org.close')}</Button><Button kind="primary" onClick={() => window.print()}>{t('org.rings.print')}</Button></div>
        <h1>{m.competition ? m.competition.name : ''} · {printing.name}</h1>
        <div class="codes">
          {(printing.seats || []).map((x) => (
            <figure key={x.id}><img src={'/api/seat-code/' + x.id} alt={seatLabel(x)} /><figcaption>{printing.name} · {seatLabel(x)}</figcaption></figure>
          ))}
        </div>
      </div>
    );
  }
  return (
    <div class="page rings" data-testid="rings">
      <section class="card">
        <h2>{t('org.rings.join_code')}</h2>
        <p class="muted">{t('org.rings.join_code.text')}</p>
        <JoinCode value={String((m.competition && m.competition.settings.join_code) || '')} />
      </section>
      {rings.map((r) => (
        <section class="card" key={r.id} data-testid={'seats-' + r.key}>
          <div class="row-fields">
            <h2>{r.name}</h2>
            <SeatCount ring={r} />
            <Button onClick={() => setPrinting(r)} testid="seat-codes">{t('org.rings.codes')}</Button>
          </div>
          <table class="board" data-testid="seat-table">
            <thead><tr><th>{t('org.rings.seat')}</th><th>{t('org.rings.judge_name')}</th><th>{t('org.rings.device')}</th><th>{t('org.rings.health')}</th><th /></tr></thead>
            <tbody>
              {(r.seats || []).map((x) => (
                <tr key={x.id} data-testid={'seat-row-' + x.id}>
                  <td>{seatLabel(x)} <a href={'/api/seat-code/' + x.id} target="_blank" rel="noreferrer" class="muted small">{t('org.rings.code')}</a></td>
                  <td>{x.kind === 'judge' ? <JudgeName seat={x} /> : null}</td>
                  <td>{x.device ? <span data-testid="seat-device">{deviceLabel(x.device)} <small class="muted">{x.device.slice(0, 6)}</small></span> : <span class="muted">{t('org.rings.free')}</span>}</td>
                  <td>{x.device && health(x.device) ? <span class={'rating ' + health(x.device)!.rating}>{health(x.device)!.connected ? health(x.device)!.rating : t('head.disconnected')}</span> : null}</td>
                  <td>
                    <AssignDevice seat={x} devices={devices} rings={rings} />
                    {x.device ? <Button onClick={() => void command('seat.release', x.id, { seat: x.id })} testid="seat-release">{t('org.rings.release')}</Button> : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <h3>{t('org.rings.layouts')}</h3>
          {(r.layouts || []).map((l) => <LayoutEditor key={l.ruleset.id + l.ruleset.version} ring={r} layout={l} />)}
          {(r.layouts || []).length === 0 ? <p class="muted">{t('org.rings.layouts.none')}</p> : null}
        </section>
      ))}
      {devices.filter((d) => d.standby).length ? (
        <section class="card">
          <h3>{t('org.rings.standby')}</h3>
          <ul>{devices.filter((d) => d.standby).map((d) => <li key={d.id}>{d.label} <small class="muted">{rings.find((r) => r.id === d.ring)?.name}</small></li>)}</ul>
        </section>
      ) : null}
    </div>
  );
}

function JoinCode(props: { value: string }) {
  const [v, setV] = useState(props.value);
  const [seen, setSeen] = useState(props.value);
  if (seen !== props.value) { setSeen(props.value); setV(props.value); }
  return (
    <div class="row-fields">
      <input type="text" value={v} onInput={(e) => setV((e.target as HTMLInputElement).value)} data-testid="join-code" placeholder={t('org.rings.join_code.none')} />
      <Button disabled={v === props.value} onClick={() => void command('competition.update', 'competition', { settings: { join_code: v } })} testid="join-code-save">{t('org.setup.save')}</Button>
    </div>
  );
}

function SeatCount(props: { ring: ManageRing }) {
  const judges = (props.ring.seats || []).filter((x) => x.kind === 'judge').length;
  const tk = (props.ring.seats || []).some((x) => x.kind === 'timekeeper');
  const [n, setN] = useState(judges);
  const [hasTK, setTK] = useState(tk);
  const [seen, setSeen] = useState(judges + '/' + tk);
  if (seen !== judges + '/' + tk) { setSeen(judges + '/' + tk); setN(judges); setTK(tk); }
  return (
    <span class="row-fields">
      <label class="field inline"><span>{t('org.rings.judges')}</span><input type="number" min={0} max={20} value={n} onInput={(e) => setN(Number((e.target as HTMLInputElement).value))} data-testid="judge-count" /></label>
      <label><input type="checkbox" checked={hasTK} onChange={(e) => setTK((e.target as HTMLInputElement).checked)} data-testid="timekeeper-seat" /> {t('org.rings.timekeeper')}</label>
      <Button disabled={n === judges && hasTK === tk} onClick={() => void command('ring.seats', props.ring.id, { ring: props.ring.id, judges: n, timekeeper: hasTK })} testid="seats-save">{t('org.setup.save')}</Button>
    </span>
  );
}

function JudgeName(props: { seat: Seat }) {
  const [v, setV] = useState(props.seat.judge_name || '');
  const [seen, setSeen] = useState(props.seat.judge_name || '');
  if (seen !== (props.seat.judge_name || '')) { setSeen(props.seat.judge_name || ''); setV(props.seat.judge_name || ''); }
  return (
    <span class="row-fields">
      <input type="text" value={v} onInput={(e) => setV((e.target as HTMLInputElement).value)} data-testid="judge-name" placeholder={t('org.rings.judge_name')} />
      {v !== (props.seat.judge_name || '') ? <Button onClick={() => void command('seat.name', props.seat.id, { seat: props.seat.id, name: v })} testid="judge-name-save">{t('org.setup.save')}</Button> : null}
    </span>
  );
}

function AssignDevice(props: { seat: Seat; devices: { id: string; label: string; ring?: string; standby?: boolean }[]; rings: ManageRing[] }) {
  const [device, setDevice] = useState('');
  const [when, setWhen] = useState<'now' | 'next-event'>('now');
  const held = new Set(props.rings.flatMap((r) => (r.seats || []).map((x) => x.device).filter(Boolean)));
  return (
    <span class="row-fields">
      <select value={device} onChange={(e) => setDevice((e.target as HTMLSelectElement).value)} data-testid="assign-device">
        <option value="">{t('org.rings.assign')}</option>
        {props.devices.filter((d) => d.id !== props.seat.device).map((d) => <option key={d.id} value={d.id}>{d.label}{d.standby ? ' · ' + t('org.rings.standby') : held.has(d.id) ? ' · ' + t('org.rings.seated') : ''}</option>)}
      </select>
      <select value={when} onChange={(e) => setWhen((e.target as HTMLSelectElement).value as 'now' | 'next-event')} data-testid="assign-when">
        <option value="now">{t('org.rings.now')}</option><option value="next-event">{t('org.rings.next_event')}</option>
      </select>
      <Button disabled={!device} onClick={() => { void command('seat.assign', props.seat.id, { seat: props.seat.id, device, when }); setDevice(''); }} testid="assign-go">{t('org.rings.move')}</Button>
    </span>
  );
}

function LayoutEditor(props: { ring: ManageRing; layout: Layout }) {
  const l = props.layout;
  const judges = (props.ring.seats || []).filter((x) => x.kind === 'judge');
  const [edit, setEdit] = useState<Record<string, string> | null>(null);
  const panels = Object.keys(l.sizes || {});
  const current = (n: number) => { const a = l.assignments[String(n)]; return a && a.panel ? a.panel + a.position : ''; };
  const options = panels.flatMap((p) => Array.from({ length: judges.length }, (_, i) => p + (i + 1)));
  const save = () => {
    const assignments: Record<string, { panel?: string; position?: number }> = {};
    for (const j of judges) {
      const v = edit![String(j.number)];
      const m = v ? /^([A-Za-z]+)(\d+)$/.exec(v) : null;
      assignments[String(j.number)] = m ? { panel: m[1], position: Number(m[2]) } : {};
    }
    void command('layout.set', props.ring.id, { ring: props.ring.id, ruleset: l.ruleset, assignments });
    setEdit(null);
  };
  return (
    <div class={`layout ${l.valid ? '' : 'invalid'}`} data-testid={'layout-' + l.ruleset.id}>
      <div class="row-fields">
        <strong>{l.ruleset.id} v{l.ruleset.version}</strong>
        <small class="muted">{l.edited ? t('org.rings.layout.edited') : t('org.rings.layout.proposed')} · {panels.map((p) => `${p}: ${l.sizes[p]}`).join(', ')}</small>
        {!l.valid ? <span class="bad" data-testid="layout-invalid">{(l.problems || []).join('; ')}</span> : <span class="ok">{t('org.rings.layout.valid')}</span>}
        {!edit ? <Button onClick={() => { const e: Record<string, string> = {}; for (const j of judges) e[String(j.number)] = current(j.number!); setEdit(e); }} testid="layout-edit">{t('org.edit')}</Button> : null}
        {l.edited ? <Button onClick={() => void command('layout.reset', props.ring.id, { ring: props.ring.id, ruleset: l.ruleset })} testid="layout-reset">{t('org.rings.layout.reset')}</Button> : null}
      </div>
      <div class="assignments">
        {judges.map((j) => (
          <span key={j.id} class="assignment">
            {t('org.seat.judge', { n: j.number || 0 })}:
            {edit ? (
              <select value={edit[String(j.number)]} onChange={(e) => setEdit({ ...edit, [String(j.number)]: (e.target as HTMLSelectElement).value })} data-testid={'assign-' + j.number}>
                <option value="">{t('shell.standby')}</option>
                {options.map((o) => <option key={o} value={o}>{o}</option>)}
              </select>
            ) : <strong data-testid={'position-' + j.number}>{current(j.number!) || t('shell.standby')}</strong>}
          </span>
        ))}
      </div>
      {edit ? <div class="row-fields"><Button onClick={() => setEdit(null)}>{t('head.cancel')}</Button><Button kind="primary" onClick={save} testid="layout-save">{t('org.setup.save')}</Button></div> : null}
    </div>
  );
}
