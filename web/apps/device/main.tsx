// The device application: join, then judge or timekeeper by the seat the
// device holds (design §2.8). The judge app is generic: it renders the input
// type the ruleset gives its panel position (3.7).
import { render } from 'preact';
import { language, loadLanguage } from '../../shared/i18n';
import { start } from '../../shared/device';
import { App } from './app';

async function main(): Promise<void> {
  await loadLanguage(language.get());
  start();
  render(<App />, document.getElementById('app')!);
}

void main();
