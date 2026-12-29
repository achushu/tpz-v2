// About (20.13): the version of the program that is running, its update
// (1.9), and whose program it is and under which licence. None of it is the
// competition's, so the page is the same before there is one.
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { bearer } from '../../../shared/net';
import { Button, Confirm } from '../../../shared/ui';
import { api, reload, token } from '../org';

const repository = 'github.com/achushu/tpz-v2';

export function AboutPage() {
  return (
    <div class="page about" data-testid="about">
      <VersionCard />
      <UpdateCard />
      <section class="card" data-testid="credits">
        <h2>{t('app.title')}</h2>
        <p>{t('org.about.copyright')}</p>
        <p>{t('org.about.licence')}</p>
        <p><a href={'https://' + repository} target="_blank" rel="noopener">{repository}</a></p>
      </section>
    </div>
  );
}

function VersionCard() {
  const [version, setVersion] = useState('');
  useEffect(() => { void api<{ version: string }>('GET', '/api/address').then((r) => { if (r.ok) setVersion(r.data.version); }); }, []);
  return (
    <section class="card" data-testid="version">
      <h2>{t('org.about.version')}</h2>
      <p><strong data-testid="running-version">{version}</strong></p>
    </section>
  );
}

interface UpdateInfo {
  available: boolean; local: boolean; version: string; previous?: string;
  last?: { at: string; from: string; to: string; outcome: string; detail?: string };
}
interface UpdatePreview {
  digest: string; from: string; to: string; to_built: string; older: boolean;
  store_format: number; refused?: string; judging: string[];
}

/**
 * The program's own update (1.8–1.10, 21.7): the organizer chooses an update
 * package, the server verifies it at once and says which version it is, and
 * on confirmation the server installs it and restarts by itself. Only the
 * server machine's own browser may do this, and a routine being judged
 * needs a second look. The page asks for the outcome until the server is
 * back, then loads the new version's applications.
 */
function UpdateCard() {
  const [info, setInfo] = useState<UpdateInfo | null>(null);
  const [preview, setPreview] = useState<UpdatePreview | null>(null);
  const [message, setMessage] = useState('');
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const [restarting, setRestarting] = useState('');
  const load = async (): Promise<UpdateInfo | null> => {
    try {
      const r = await api<UpdateInfo>('GET', '/api/update');
      if (!r.ok) return null;
      setInfo(r.data);
      return r.data;
    } catch { return null; } // the server is away while it restarts
  };
  useEffect(() => { void load(); }, []);
  if (!info) return null;

  const check = async (file: File) => {
    setBusy(true); setPreview(null); setMessage(t('org.update.checking'));
    try {
      const r = await fetch('/api/update/package', { method: 'POST', headers: { 'Content-Type': 'application/zip', ...bearer(token()) }, body: file });
      const data = (await r.json()) as UpdatePreview & { error?: string };
      if (r.ok) { setPreview(data); setMessage(''); } else setMessage(data.error || t('org.update.failed'));
    } catch { setMessage(t('org.update.failed')); }
    setBusy(false);
  };
  const apply = async () => {
    if (!preview) return;
    setAsking(false); setBusy(true); setMessage('');
    const asked = Date.now();
    const r = await api<{ error?: string }>('POST', '/api/update/apply', { digest: preview.digest, confirm_judging: preview.judging.length > 0 });
    if (!r.ok) { setBusy(false); setMessage((r.data && r.data.error) || t('org.update.failed')); return; }
    setRestarting(preview.to);
    for (let i = 0; i < 180; i++) {
      await new Promise((done) => window.setTimeout(done, 1000));
      const now = await load();
      // The outcome is written by the server machine, whose clock this page shares (21.7).
      if (now && now.last && new Date(now.last.at).getTime() > asked - 2000) {
        setRestarting(''); setBusy(false); setPreview(null);
        if (now.last.outcome === 'updated') window.setTimeout(reload, 1500);
        return;
      }
    }
    setRestarting(''); setBusy(false); setMessage(t('org.update.lost'));
  };
  const last = info.last;
  return (
    <section class="card" data-testid="update">
      <h2>{t('org.update.title')}</h2>
      <p class="muted">{t('org.update.text')}</p>
      {last ? (
        <p class={last.outcome === 'updated' ? 'muted small' : 'error small'} data-testid="update-last" data-outcome={last.outcome}>
          {t('org.update.outcome.' + last.outcome, { from: last.from, to: last.to, time: new Date(last.at).toLocaleString() })}{last.detail ? ' ' + last.detail : ''}
          {info.previous ? ' ' + t('org.update.previous', { version: info.previous }) : ''}
        </p>
      ) : null}
      {!info.available ? <p class="muted" data-testid="update-unavailable">{t('org.update.unavailable')}</p>
        : !info.local ? <p class="muted" data-testid="update-remote">{t('org.update.remote')}</p>
        : restarting ? <p data-testid="update-restarting">{t('org.update.restarting', { to: restarting })}</p>
        : (
          <div>
            <div class="row-fields">
              {/* Emptied when it is opened, so that choosing the same file again checks it again. */}
              <input type="file" accept=".zip" disabled={busy} onClick={(e) => { e.currentTarget.value = ''; setPreview(null); setMessage(''); }}
                onChange={(e) => { const f = e.currentTarget.files; if (f && f.length) void check(f[0]); }} data-testid="update-file" />
              <span class="muted" data-testid="update-message">{message}</span>
            </div>
            {preview ? (
              <div data-testid="update-preview">
                <p><strong data-testid="update-version">{t('org.update.version', { to: preview.to, built: new Date(preview.to_built).toLocaleString(), from: preview.from })}</strong></p>
                {preview.older ? <p class="warn" data-testid="update-older">{t('org.update.older')}</p> : null}
                {!preview.store_format ? <p class="warn" data-testid="update-unknown-format">{t('org.update.unknown_format')}</p> : null}
                {preview.judging.length ? <p class="warn" data-testid="update-judging">{t('org.update.judging', { rings: preview.judging.join(', ') })}</p> : null}
                {preview.refused ? <p class="error" data-testid="update-refused">{preview.refused}</p> : null}
                <Button kind="danger" disabled={busy || !!preview.refused} onClick={() => setAsking(true)} testid="update-apply">{t('org.update.apply')}</Button>
              </div>
            ) : null}
          </div>
        )}
      {asking && preview ? (
        <Confirm title={t('org.update.confirm.title')} text={t('org.update.confirm.text', { to: preview.to })} yes={t('org.update.apply')} danger onYes={() => void apply()} onNo={() => setAsking(false)} testid="update-confirm">
          {preview.judging.length ? <p class="warn">{t('org.update.judging', { rings: preview.judging.join(', ') })}</p> : null}
        </Confirm>
      ) : null}
    </section>
  );
}
