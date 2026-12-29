// The competition's own page (2.1, 1.4): the addresses devices open; until
// the start, the steps of getting ready (20.16); the import, which is what
// makes the competition (2.3); the rulesets (3.3); and the reset to before any
// event was judged (13.10). Until there is a competition the page is the import
// and the rulesets, which a file may need added before it. The status and its
// commands are in the header (19.10), and the settings on a page of their own.
import { useEffect, useRef, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button, Field, Modal } from '../../../shared/ui';
import { api, newID, state } from '../org';
import { GettingReady } from '../checklist';
import { useScrollTo } from '../address';
import { Import } from './import';
import { Rulesets } from './rulesets';

/** `part` is what the address names of the page: `import`, `rulesets`, or nothing. */
export function SetupPage(props: { part?: string }) {
  const s = useStore(state);
  const m = s.manage!;
  const comp = m.competition;
  useScrollTo(props.part || '');
  return (
    <div class="page setup" data-testid="setup">
      {comp ? <AddressCard key="address" /> : null}
      {/* Until the competition starts, what is left to do before it can (20.16). */}
      {comp && comp.status === 'setup' ? <GettingReady key="ready" manage={m} /> : null}
      <Import key="import" />
      <Rulesets key="rulesets" />
      {comp ? <ResetCard key="reset" name={comp.name} /> : null}
    </div>
  );
}

/**
 * Reset (13.10): back to before any event was judged, after a confirmation
 * that states the effect and takes the account's password (21.9). The setup
 * stays; the audit trail keeps the rest.
 */
function ResetCard(props: { name: string }) {
  const [asking, setAsking] = useState(false);
  const [done, setDone] = useState(false);
  return (
    <section class="card danger-zone" data-testid="reset">
      <h2>{t('org.setup.reset.title')}</h2>
      <p class="muted">{t('org.setup.reset.text')}</p>
      <div class="row-fields">
        <Button kind="danger" onClick={() => { setDone(false); setAsking(true); }} testid="reset-competition">{t('org.setup.reset.button')}</Button>
        {done ? <span class="muted" data-testid="reset-done">{t('org.setup.reset.done')}</span> : null}
      </div>
      {asking ? <ResetDialog name={props.name} onClose={() => setAsking(false)} onDone={() => { setAsking(false); setDone(true); }} /> : null}
    </section>
  );
}

/**
 * The reset's confirmation (13.10, 21.9). It is the server that checks the
 * password and resets: the dialog stays open, with the reason, until the
 * server has done so, and a reset is sent no other way. The password is
 * kept only while the dialog is open and is cleared when it was wrong.
 */
function ResetDialog(props: { name: string; onClose: () => void; onDone: () => void }) {
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => { if (field.current) field.current.focus(); }, []);
  const reset = async () => {
    if (!password || busy) return;
    setBusy(true); setError('');
    const r = await api<{ error?: string }>('POST', '/api/reset', { id: newID('reset'), password });
    setBusy(false);
    if (r.ok) { props.onDone(); return; }
    setPassword('');
    setError(r.status === 403 ? t('org.setup.reset.wrong') : (r.data.error || ''));
    if (field.current) field.current.focus();
  };
  return (
    <Modal form onClose={props.onClose} testid="reset-confirm">
      <h2>{t('org.setup.reset.title')}</h2>
      <p>{t('org.setup.reset.confirm', { name: props.name })}</p>
      <Field label={t('org.setup.reset.password')}>
        <input type="password" ref={field} value={password} autocomplete="current-password"
          onInput={(e) => { setPassword(e.currentTarget.value); setError(''); }}
          onKeyDown={(e) => { if (e.key === 'Enter') void reset(); }} data-testid="reset-password" /></Field>
      {error ? <p class="error" data-testid="reset-error">{error}</p> : null}
      <div class="actions">
        <Button onClick={props.onClose} testid="confirm-no">{t('head.cancel')}</Button>
        <Button kind="danger" disabled={!password || busy} onClick={() => void reset()} testid="confirm-yes">{t('org.setup.reset.yes')}</Button>
      </div>
    </Modal>
  );
}

/** The addresses clients open, and the scannable code of the first (1.3), shown when it is asked for. */
function AddressCard() {
  const [info, setInfo] = useState<{ addresses: string[]; code: string } | null>(null);
  const [showing, setShowing] = useState(false);
  useEffect(() => { void api<{ addresses: string[]; code: string }>('GET', '/api/address').then((r) => { if (r.ok) setInfo(r.data); }); }, []);
  if (!info) return null;
  return (
    <section class="card" data-testid="address">
      <h2>{t('org.address.title')}</h2>
      <p class="muted">{t(info.addresses.length > 1 ? 'org.address.text.several' : 'org.address.text.one')}</p>
      <ul class="addresses">
        {info.addresses.map((a, i) => (
          <li key={a}>
            <strong data-testid="address-url">{a}</strong>
            {i === 0 ? <Button onClick={() => setShowing(!showing)} testid="address-code-toggle">{t('org.address.code')}</Button> : null}
            {i === 0 && showing ? <img src={info.code} alt={a} data-testid="address-code" /> : null}
          </li>
        ))}
      </ul>
    </section>
  );
}
