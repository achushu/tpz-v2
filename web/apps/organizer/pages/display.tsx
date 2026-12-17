// Display (14.10): what the ring displays and the venue board show, set once
// for the competition. The result screen: how long a result is held, whether
// the judges' scores are listed and whether in a random order, whether the
// rank shows.
// The routine on the floor: the running time (6.1) and what the panels have
// decided so far, their deductions and the declared difficulty (14.11). And
// the displays' language (20.5). A ring's display mode is not a setting: it
// is set ring by ring on Operations (14.5).
import { t } from '../../../shared/i18n';
import { useStore } from '../../../shared/store';
import { command, state } from '../org';
import { Setting } from '../setting';

export function DisplayPage() {
  const s = useStore(state);
  const comp = s.manage!.competition;
  if (!comp) return <div class="page display-settings" data-testid="display-settings"><p class="muted" data-testid="display-none">{t('org.display.none')}</p></div>;
  const settings = comp.settings || {};
  const set = (key: string, value: unknown) => void command('competition.update', 'competition', { settings: { [key]: value } });
  // A setting that is a yes or no, with what it is until the organizer sets it.
  const toggle = (key: string, fallback: boolean, testid: string) => (
    <Setting label={t('org.setting.' + key)} value={(typeof settings[key] === 'boolean' ? settings[key] : fallback) ? 'on' : 'off'} kind="toggle" onSave={(v) => set(key, v === 'on')} testid={testid} />
  );
  return (
    <div class="page display-settings" data-testid="display-settings">
      <section class="card">
        <h2>{t('org.display.result')}</h2>
        <p class="muted">{t('org.display.result.text')}</p>
        <Setting label={t('org.setting.display_result_seconds')} value={String(settings.display_result_seconds ?? 20)} kind="number" min={1} onSave={(v) => set('display_result_seconds', Number(v))} testid="setting-display-seconds" />
        {toggle('display_show_scores', true, 'setting-display-scores')}
        {toggle('display_randomize_scores', true, 'setting-display-randomize')}
        {toggle('display_show_rank', true, 'setting-display-rank')}
      </section>
      <section class="card">
        <h2>{t('org.display.floor')}</h2>
        <p class="muted">{t('org.display.floor.text')}</p>
        {toggle('display_show_timer', false, 'setting-display-timer')}
        {toggle('display_live_deductions', false, 'setting-display-live-deductions')}
        {toggle('display_live_difficulty', false, 'setting-display-live-difficulty')}
      </section>
      <section class="card">
        <h2>{t('org.display.language')}</h2>
        <Setting label={t('org.setting.display_language')} value={String(settings.display_language || 'en')} kind="lang" onSave={(v) => set('display_language', v)} testid="setting-display-language" />
      </section>
    </div>
  );
}
