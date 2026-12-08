// The head judge application (task 33, design §2.8): run-of-show, navigation,
// timer, pairing; inputs by panel position with each seat's connection
// state; entry on a position's behalf and the optional own score;
// adjustments; the single publish confirmation; reopen; declaration
// correction. The Ready? request is the organizer's (19.13). Commands are
// queued offline like every ring-side app (6.3), each naming its routine and
// expected state.
import { render } from 'preact';
import { language, loadLanguage } from '../../shared/i18n';
import { start } from '../../shared/device';
import { HeadApp } from './app';

async function main(): Promise<void> {
  await loadLanguage(language.get());
  start();
  render(<HeadApp />, document.getElementById('app')!);
}

void main();
