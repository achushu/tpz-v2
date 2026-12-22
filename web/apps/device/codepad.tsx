// The code pad (8.13, task 104; code-pad-design.md): the digits and the
// letters the panel's codes use, in place of a tablet's on-screen keyboard.
// It draws what it is given and reports what is pressed; which mark it is on,
// and everything a code does once it is in the box, are marks.tsx's.
//
// Its letters and its dimming are read from the ruleset's table alone: a key
// is dimmed where no code of the table goes on with it, never for the event's
// style (8.2). Its keys are no stops of the Tab key (8.12) and do not take the
// cursor from a code box, so that a keyboard goes on typing there.
import { t } from '../../shared/i18n';
import { codeBegins, codeHasLonger, codeLetters, findCode } from '../../shared/ruleset';
import type { Definition } from '../../shared/types';

export interface PadMark { n: number; time: string; value: string }

export function CodePad(props: {
  def: Definition; table: string;
  /** Where it stands (2.6 of the design): under the rows, beside them, or under the chart. */
  place: 'under' | 'beside' | 'chart';
  /** The mark being coded; none once every mark has a code, or when it was removed. */
  mark: PadMark | null;
  /** Whether every mark has a code, which is said where the pad is on none. */
  all: boolean;
  /** Whether there is a mark for Next to go to. */
  more: boolean;
  onValue: (value: string) => void; onNext: () => void; onClose: () => void;
}) {
  const { def, table, mark } = props;
  const value = mark ? mark.value : '';
  // A key after a complete code that no longer one begins with starts a new code.
  const base = findCode(def, table, value) && !codeHasLonger(def, table, value) ? '' : value;
  const letters = codeLetters(def, table);
  const key = (k: string, row: number, column: number) => (
    <button type="button" key={k} class="key" tabIndex={-1} style={{ gridRow: String(row), gridColumn: String(column) }} disabled={!mark || !codeBegins(def, table, base + k)}
      onClick={() => props.onValue(base + k)} data-testid={'pad-key-' + k}>{k}</button>
  );
  return (
    <div class={`code-pad ${props.place}`} data-testid="code-pad" data-place={props.place} onMouseDown={(e) => e.preventDefault()}>
      <div class="pad-head">
        <button type="button" class="key pad-close" tabIndex={-1} onClick={props.onClose} aria-label={t('marks.pad.close')} title={t('marks.pad.close')} data-testid="pad-close">×</button>
        <span class="pad-which" data-testid="pad-which">{mark ? t('marks.pad.which', { n: mark.n, time: mark.time }) : props.all ? t('marks.pad.all') : ''}</span>
        {mark ? <strong class="pad-value" data-testid="pad-value">{value}</strong> : null}
      </div>
      <div class="pad-keys">
        {['1', '2', '3', '4', '5', '6', '7', '8', '9'].map((k, i) => key(k, Math.floor(i / 3) + 1, (i % 3) + 1))}
        {letters[0] ? key(letters[0], 4, 1) : null}
        {key('0', 4, 2)}
        {letters[1] ? key(letters[1], 4, 3) : null}
        {letters.slice(2).map((k, i) => key(k, Math.floor(i / 3) + 5, (i % 3) + 1))}
        <button type="button" class="key pad-delete" tabIndex={-1} disabled={!mark || value === ''} onClick={() => props.onValue(value.slice(0, -1))} data-testid="pad-delete">{t('marks.pad.delete')}</button>
        <button type="button" class="key pad-next" tabIndex={-1} disabled={!props.more} onClick={props.onNext} data-testid="pad-next">{t('marks.pad.next')}</button>
      </div>
    </div>
  );
}
