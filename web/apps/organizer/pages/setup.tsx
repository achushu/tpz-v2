// The competition's own page (2.1, 1.4): the address devices open; until
// the start, the steps of getting ready (20.16); its name
// and theme; its labels; the settings that steer the judging (auto-advance,
// the score's undo window, head judge abandonment); and the reset to before
// any event was judged (13.10). The status and its commands are in the
// header (19.10), the join code is with the seats it guards, the timing
// defaults are on the Timing page, the displays' settings on the Display
// page, and what looks after the server is on the System page.
import { useEffect, useRef, useState } from 'preact/hooks';
import { t, textOr } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { themes } from '../../../shared/theme';
import { Button, Modal } from '../../../shared/ui';
import { api, command, labelCategories, newID, saveSettings, state } from '../org';
import { Setting } from '../setting';
import { GettingReady } from '../checklist';

export function SetupPage() {
  const s = useStore(state);
  const m = s.manage!;
  const comp = m.competition;
  const [name, setName] = useState(comp ? comp.name : '');
  const [theme, setTheme] = useState(comp ? comp.theme : 'red');
  const settings = (comp && comp.settings) || {};
  const [labelText, setLabelText] = useState<Record<string, string>>({});

  const create = () => void command('competition.create', 'competition', { name, theme });
  const update = (patch: Record<string, unknown>) => void command('competition.update', 'competition', patch);
  const setSetting = (key: string, value: unknown) => saveSettings({ [key]: value });

  return (
    <div class="page setup" data-testid="setup">
      <AddressCard />
      {/* Until the competition starts, what is left to do before it can (20.16). */}
      {comp && comp.status === 'setup' ? <GettingReady manage={m} /> : null}
      <section class="card">
        <h2>{t('org.setup.competition')}</h2>
        <div class="row-fields">
          <label class="field"><span>{t('org.setup.name')}</span><input type="text" value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} data-testid="comp-name" /></label>
          <label class="field"><span>{t('org.setup.theme')}</span>
            <select value={theme} onChange={(e) => setTheme((e.target as HTMLSelectElement).value)} data-testid="comp-theme">{themes.map((x) => <option key={x} value={x}>{textOr('theme.' + x, x)}</option>)}</select></label>
          {!comp ? <Button kind="primary" disabled={!name.trim()} onClick={create} testid="comp-create">{t('org.setup.create')}</Button>
            : <Button kind="primary" disabled={!name.trim() || (name === comp.name && theme === comp.theme)} onClick={() => update({ name, theme })} testid="comp-save">{t('org.setup.save')}</Button>}
        </div>
      </section>
      {comp ? (
        <section class="card">
          <h2>{t('org.setup.labels')}</h2>
          <p class="muted">{t('org.setup.labels.text')}</p>
          {labelCategories.map(({ key: c, field }) => {
            // Save is for what was typed and differs from the list as it stands (20.19).
            const set = (m.labels[c] || []).join(', ');
            const typed = labelText[c] !== undefined ? labelText[c] : set;
            return (
              <div class="row-fields" key={c}>
                <label class="field"><span>{t('org.label.' + field)}</span>
                  <input type="text" value={typed} onInput={(e) => setLabelText({ ...labelText, [c]: (e.target as HTMLInputElement).value })} data-testid={'labels-' + field} /></label>
                <Button disabled={typed === set} onClick={() => { const values = typed.split(',').map((x) => x.trim()).filter(Boolean); void command('labels.set', 'labels/' + c, { category: c, values }); }} testid={'labels-save-' + field}>{t('org.setup.save')}</Button>
              </div>
            );
          })}
        </section>
      ) : null}
      {comp ? (
        <section class="card" data-testid="judging-settings">
          <h2>{t('org.setup.settings')}</h2>
          <Setting label={t('org.setting.auto_advance')} value={settings.auto_advance === false ? 'off' : 'on'} kind="toggle" onSave={(v) => setSetting('auto_advance', v === 'on')} testid="setting-auto-advance" />
          <Setting label={t('org.setting.auto_advance_seconds')} value={String(settings.auto_advance_seconds ?? 8)} kind="number" onSave={(v) => setSetting('auto_advance_seconds', Number(v))} testid="setting-auto-advance-seconds" />
          {/* How long a judge's device holds a score before sending it, for Undo (7.10): 0 to 10 whole seconds, 0 for none. */}
          <Setting label={t('org.setting.score_undo_seconds')} value={String(settings.score_undo_seconds ?? 2)} kind="number" min={0} max={10} whole onSave={(v) => setSetting('score_undo_seconds', Number(v))} testid="setting-score-undo" />
          <Setting label={t('org.setting.head_judge_abandon_seconds')} value={String(settings.head_judge_abandon_seconds ?? 120)} kind="number" onSave={(v) => setSetting('head_judge_abandon_seconds', Number(v))} testid="setting-abandon" />
          <p class="muted small" data-testid="settings-elsewhere">{t('org.setup.settings.elsewhere')} <a href="#rings">{t('org.nav.rings')}</a> · <a href="#timing">{t('org.nav.timing')}</a> · <a href="#display">{t('org.nav.display')}</a> · <a href="#system">{t('org.nav.system')}</a></p>
        </section>
      ) : null}
      {comp ? <ResetCard name={comp.name} /> : null}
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
      <label class="field"><span>{t('org.setup.reset.password')}</span>
        <input type="password" ref={field} value={password} autocomplete="current-password"
          onInput={(e) => { setPassword((e.target as HTMLInputElement).value); setError(''); }}
          onKeyDown={(e) => { if (e.key === 'Enter') void reset(); }} data-testid="reset-password" /></label>
      {error ? <p class="error" data-testid="reset-error">{error}</p> : null}
      <div class="actions">
        <Button onClick={props.onClose} testid="confirm-no">{t('head.cancel')}</Button>
        <Button kind="danger" disabled={!password || busy} onClick={() => void reset()} testid="confirm-yes">{t('org.setup.reset.yes')}</Button>
      </div>
    </Modal>
  );
}

/** The address clients open and its scannable code (1.3). */
function AddressCard() {
  const [info, setInfo] = useState<{ address: string; code: string; version: string } | null>(null);
  useEffect(() => { void api<{ address: string; code: string; version: string }>('GET', '/api/address').then((r) => { if (r.ok) setInfo(r.data); }); }, []);
  if (!info) return null;
  return (
    <section class="card address-card" data-testid="address">
      <h2>{t('org.address.title')}</h2>
      <div class="row-fields">
        <img src={info.code} alt="" class="address-code" />
        <div>
          <p><strong data-testid="address-url">{info.address}</strong></p>
          <p class="muted small">{t('org.address.text')}</p>
          <p class="muted small">{t('org.address.version', { version: info.version })}</p>
        </div>
      </div>
    </section>
  );
}
