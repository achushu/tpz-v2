// Getting ready (20.16): what stands between a new competition and its
// start, in the order it is done, each step with its state as the server's
// views give it and a way to the page where it is done. It decides nothing:
// the competition can be started with any step open. Above the steps is the
// competition's planned start (26.13), which is saved with the card.
import type { ComponentChildren } from 'preact';
import { t } from '../../shared/i18n';
import type { ManageView } from '../../shared/orgtypes';
import { saveSettings } from './org';
import { useReadiness, worstOf } from './readiness';
import { startField, startPatch } from './ringtimes';
import { outcome, SaveCard, Setting, useCard } from './setting';

type Done = 'yes' | 'no' | 'optional';

function Step(props: { id: string; done: Done; label: string; detail: string; children: ComponentChildren }) {
  return (
    <li class={'ready-step ' + props.done} data-testid={'ready-' + props.id} data-done={props.done}>
      <span class="ready-mark" aria-hidden="true">{props.done === 'yes' ? '✓' : props.done === 'optional' ? '–' : '○'}</span>
      <span class="ready-label">{props.label}</span>
      <span class="muted ready-detail">{props.detail}</span>
      <span class="ready-links">{props.children}</span>
    </li>
  );
}

export function GettingReady(props: { manage: ManageView }) {
  const m = props.manage;
  const comp = m.competition!;
  const settings = comp.settings || {};
  const card = useCard('getting-ready', t('org.ready.title'), { start: startField(settings) }, async (changed, v) => {
    const { patch, back } = startPatch(settings, v.start);
    return outcome(await saveSettings(patch, { label: t('org.undo.start', { name: comp.name }), steps: [back] }), changed);
  });
  const competitors = (m.competitors || []).filter((c) => c.status === 'active').length;
  const rings = (m.rings || []).filter((r) => r.status === 'active');
  const events = (m.events || []).filter((e) => e.status === 'active');
  const empty = events.filter((e) => !(e.entries || []).some((x) => x.status === 'active')).length;
  // The rings that judge something, and of those the ones whose seats cannot run an event's ruleset (4.3).
  const judging = rings.filter((r) => events.some((e) => e.ring === r.id));
  const unseated = judging.filter((r) => !(r.seats || []).length || (r.layouts || []).some((l) => !l.valid));
  const seats = judging.flatMap((r) => r.seats || []);
  const held = seats.filter((x) => x.device).length;
  // The server's own check of the venue (19.11) is the last step before the start.
  const [rep] = useReadiness(10_000);
  const verdict = rep ? worstOf(rep.items || []) : '';
  const is = (ok: boolean): Done => (ok ? 'yes' : 'no');
  return (
    <SaveCard card={card} testid="getting-ready">
      <div class="form-grid"><Setting card={card} name="start" testid="competition-start" /></div>
      <p class="muted">{t('org.ready.text')}</p>
      <ol class="ready-steps">
        <Step id="roster" done={is(competitors > 0)} label={t('org.ready.roster')} detail={t('org.ready.roster.detail', { n: competitors })}>
          <a href="#import">{t('org.import.title')}</a> · <a href="#roster">{t('org.nav.roster')}</a>
        </Step>
        <Step id="events" done={is(events.length > 0 && empty === 0)} label={t('org.ready.events')}
          detail={t('org.ready.events.detail', { events: events.length, rings: rings.length }) + (empty ? ' · ' + t('org.ready.events.empty', { n: empty }) : '')}>
          <a href="#events">{t('org.nav.events')}</a>
        </Step>
        <Step id="seats" done={is(judging.length > 0 && unseated.length === 0)} label={t('org.ready.seats')}
          detail={unseated.length ? t('org.ready.seats.needed', { rings: unseated.map((r) => r.name).join(', ') }) : judging.length ? t('org.ready.seats.detail', { n: seats.length }) : ''}>
          {unseated.length ? unseated.map((r, i) => [i ? ' · ' : '', <a key={r.id} href={'#rings/' + r.key}>{r.name}</a>]) : <a href="#rings">{t('org.nav.rings')}</a>}
        </Step>
        <Step id="join-code" done={settings.join_code ? 'yes' : 'optional'} label={t('org.ready.join_code')} detail={t(settings.join_code ? 'org.ready.set' : 'org.ready.join_code.none')}>
          <a href="#settings/join-code">{t('org.nav.settings')}</a>
        </Step>
        {/* Backups are on until the location is emptied, but until one is set they are on the disk they are to guard against (17.5). */}
        <Step id="backup" done={settings.backup_location === undefined ? 'optional' : is(settings.backup_location !== '')} label={t('org.ready.backup')} detail={settings.backup_location === undefined ? t('org.ready.backup.default') : String(settings.backup_location) || t('org.ready.backup.none')}>
          <a href="#settings/backups">{t('org.nav.settings')}</a>
        </Step>
        <Step id="devices" done={is(seats.length > 0 && held === seats.length)} label={t('org.ready.devices')} detail={t('org.ready.devices.detail', { held, seats: seats.length })}>
          <a href="#rings">{t('org.nav.rings')}</a> · <a href="#ops/devices">{t('org.ops.tab.devices')}</a>
        </Step>
        <Step id="readiness" done={is(verdict === 'pass')} label={t('org.ready.readiness')} detail={verdict ? t('org.ops.verdict.' + verdict) : ''}>
          <a href="#ops/readiness">{t('org.ops.tab.readiness')}</a>
        </Step>
      </ol>
      <p class="muted small">{t('org.ready.start')}</p>
    </SaveCard>
  );
}
