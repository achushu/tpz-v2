// The organizer application (Phase 6): sign-in at first start or with the
// account, then the boards, import, seats and layouts, operations, audit
// and timing pages.
import { render } from 'preact';
import { useState } from 'preact/hooks';
import { language, loadLanguage, t } from '../../shared/i18n';
import { Button, LanguageSwitch } from '../../shared/ui';
import { api, setToken, start, token } from './org';
import { App } from './app';

function SignIn(props: { first: boolean; onDone: (user: string) => void }) {
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    setBusy(true); setError('');
    const r = await fetch(props.first ? '/api/first-start' : '/api/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name, password }) });
    const data = (await r.json()) as { session?: string; error?: string };
    if (!r.ok) { setBusy(false); setError(data.error || 'refused'); return; }
    if (props.first) {
      const l = await fetch('/api/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name, password }) });
      const ld = (await l.json()) as { session?: string; error?: string };
      if (!l.ok || !ld.session) { setBusy(false); setError(ld.error || 'refused'); return; }
      setToken(ld.session);
    } else {
      setToken(data.session!);
    }
    props.onDone(name);
  };
  return (
    <main class="centered signin" data-testid={props.first ? 'first-start' : 'sign-in'}>
      <h1>{props.first ? t('org.first.title') : t('org.signin.title')}</h1>
      <p class="muted">{props.first ? t('org.first.text') : ''}</p>
      <label class="field"><span>{t('org.signin.name')}</span><input type="text" value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} data-testid="signin-name" /></label>
      <label class="field"><span>{t('org.signin.password')}</span><input type="password" value={password} onInput={(e) => setPassword((e.target as HTMLInputElement).value)} data-testid="signin-password" onKeyDown={(e) => { if (e.key === 'Enter') void submit(); }} /></label>
      {error ? <p class="error" data-testid="signin-error">{error}</p> : null}
      <Button kind="primary" disabled={busy || !name || !password} onClick={() => void submit()} testid="signin-submit">{props.first ? t('org.first.submit') : t('org.signin.submit')}</Button>
      {props.first ? <Restore /> : null}
      <LanguageSwitch />
    </main>
  );
}

/**
 * The other way to start (17.6): restore a competition log file into this
 * empty location. The server rebuilds the state from the file's log and
 * checks it before anything is replaced; the competition's own organizer
 * account then signs in.
 */
function Restore() {
  const [file, setFile] = useState<File | null>(null);
  const [message, setMessage] = useState('');
  const [busy, setBusy] = useState(false);
  const restore = async () => {
    if (!file) return;
    setBusy(true); setMessage('…');
    const r = await fetch('/api/restore', { method: 'POST', headers: { 'Content-Type': 'application/zip' }, body: file });
    const data = (await r.json()) as { message?: string; error?: string };
    if (!r.ok) { setBusy(false); setMessage(data.error || 'refused'); return; }
    setMessage(data.message || 'restored');
    window.setTimeout(() => location.reload(), 1500);
  };
  return (
    <div class="restore" data-testid="restore">
      <h2>{t('org.restore.title')}</h2>
      <p class="muted small">{t('org.restore.text')}</p>
      <input type="file" accept=".zip" onChange={(e) => { const f = (e.target as HTMLInputElement).files; setFile(f && f.length ? f[0] : null); }} data-testid="restore-file" />
      <Button disabled={busy || !file} onClick={() => void restore()} testid="restore-submit">{t('org.restore.submit')}</Button>
      {message ? <p class="muted" data-testid="restore-message">{message}</p> : null}
    </div>
  );
}

function Root() {
  const [phase, setPhase] = useState<'loading' | 'first' | 'signin' | 'app'>('loading');
  const [user, setUser] = useState('');
  if (phase === 'loading') {
    void (async () => {
      const fs = await fetch('/api/first-start');
      const { first_start } = (await fs.json()) as { first_start: boolean };
      if (first_start) { setPhase('first'); return; }
      if (token()) {
        const s = await api<{ user: string }>('GET', '/api/session');
        if (s.ok) { setUser(s.data.user); start(s.data.user); setPhase('app'); return; }
        // Only a session the server refused is forgotten, not one it could not be asked about.
        if (s.status === 401) setToken('');
      }
      setPhase('signin');
    })();
    return <main class="centered"><p>{t('join.opening')}</p></main>;
  }
  if (phase === 'first' || phase === 'signin') {
    return <SignIn first={phase === 'first'} onDone={(u) => { setUser(u); start(u); setPhase('app'); }} />;
  }
  return <App user={user} onSignOut={() => { setToken(''); location.reload(); }} />;
}

async function main(): Promise<void> {
  await loadLanguage(language.get());
  render(<Root />, document.getElementById('app')!);
}

void main();
