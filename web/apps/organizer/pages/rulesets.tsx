// Ruleset management (task 38; 3.3–3.6): the loaded definitions, adding one
// with every problem reported by location. It stands under the events board,
// where a version is assigned to an event and the guarded change lives; the
// address `#rulesets` opens that page at this part (the events page brings
// it into view).
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { Button } from '../../../shared/ui';
import { api, online, state } from '../org';

export function Rulesets() {
  const s = useStore(state);
  const m = s.manage!;
  const [source, setSource] = useState('');
  const [result, setResult] = useState('');
  const [error, setError] = useState('');
  const add = async () => {
    setError(''); setResult('');
    const r = await api<{ ref?: { id: string; version: number }; error?: string }>('POST', '/api/rulesets', { source });
    if (r.ok) { setResult(t('org.rulesets.added', { id: r.data.ref!.id, version: r.data.ref!.version })); setSource(''); }
    else setError(r.data.error || 'refused');
  };
  const usage = (id: string, version: number) => (m.events || []).filter((e) => e.ruleset.id === id && e.ruleset.version === version && e.status === 'active').map((e) => e.name);
  return (
    <div class="page rulesets" data-testid="rulesets" id="rulesets">
      <section class="card">
        <h2>{t('org.rulesets.title')}</h2>
        <table class="board">
          <thead><tr><th>{t('org.rulesets.id')}</th><th>{t('org.rulesets.version')}</th><th>{t('org.rulesets.name')}</th><th>{t('org.rulesets.pairing')}</th><th>{t('org.rulesets.events')}</th></tr></thead>
          <tbody>
            {(m.rulesets || []).map((r) => (
              <tr key={r.id + r.version} data-testid={'ruleset-' + r.id + '-' + r.version}>
                <td>{r.id} {r.shipped ? <small class="muted">{t('org.rulesets.shipped')}</small> : null}</td><td>{r.version}</td><td>{r.name}</td><td>{r.pairing ? '✓' : ''}</td>
                <td class="muted">{usage(r.id, r.version).join(', ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <p class="muted">{t('org.rulesets.change.text')}</p>
      </section>
      <section class="card">
        <h2>{t('org.rulesets.add')}</h2>
        <div class="row-fields">
          <input type="file" accept=".yaml,.yml" onChange={(e) => { const f = (e.target as HTMLInputElement).files![0]; if (!f) return; const r = new FileReader(); r.onload = () => setSource(String(r.result || '')); r.readAsText(f); }} data-testid="ruleset-file" />
        </div>
        <textarea value={source} onInput={(e) => setSource((e.target as HTMLTextAreaElement).value)} rows={12} data-testid="ruleset-source" spellcheck={false} />
        <div class="row-fields">
          <Button kind="primary" disabled={!source.trim() || !online()} onClick={() => void add()} testid="ruleset-add">{t('org.rulesets.add')}</Button>
        </div>
        {error ? <pre class="error" data-testid="ruleset-error">{error}</pre> : null}
        {result ? <p class="ok" data-testid="ruleset-added">{result}</p> : null}
      </section>
    </div>
  );
}
