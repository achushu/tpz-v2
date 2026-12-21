// One setting of the competition as the organizer's pages edit it, and the
// one way it is saved (20.19). What is chosen is saved when it is chosen: a
// yes or no is a box, ticked or not, and a language a list. What is typed
// holds a draft and has Save, which is enabled once the draft differs from
// what is set. A number is saved only as one: an emptied box is not zero,
// which for some settings means at once or never. A number may have a most
// and may have to be whole; the server checks the same, and this is only the
// earlier word.
import { t } from '../../shared/i18n';
import { useDraft } from '../../shared/store';
import { Button } from '../../shared/ui';

/** Whether what was typed is a number, and no less than `min`. */
export function numberFrom(v: string, min: number): boolean {
  return v.trim() !== '' && isFinite(Number(v)) && Number(v) >= min;
}

/** Whether a save's answer says the server did not take it. A save that answers nothing is taken as made. */
function refused(answer: unknown): boolean {
  return !!answer && (answer as { accepted?: boolean }).accepted === false;
}

export function Setting(props: { label: string; value: string; kind?: 'text' | 'number' | 'toggle' | 'lang'; /** The least a number may be, 0 unless given. */ min?: number;
  /** The most a number may be. */ max?: number; /** The number must be whole. */ whole?: boolean;
  /** Saves the value; what it answers, awaited, says whether a choice was taken. */ onSave: (v: string) => unknown; testid: string }) {
  const [v, setV] = useDraft(props.value);
  const min = props.min || 0;
  const valid = props.kind !== 'number' || (numberFrom(v, min) && (props.max === undefined || Number(v) <= props.max) && (!props.whole || Number(v) % 1 === 0));
  if (props.kind === 'toggle') {
    // A choice the server did not take leaves the box as the setting stands.
    const choose = async (box: HTMLInputElement) => { if (refused(await props.onSave(box.checked ? 'on' : 'off'))) box.checked = props.value === 'on'; };
    return (
      <div class="row-fields setting">
        <label class="check"><input type="checkbox" checked={props.value === 'on'} onChange={(e) => void choose(e.target as HTMLInputElement)} data-testid={props.testid} /> {props.label}</label>
      </div>
    );
  }
  if (props.kind === 'lang') {
    const choose = async (list: HTMLSelectElement) => { if (refused(await props.onSave(list.value))) list.value = props.value; };
    return (
      <div class="row-fields setting">
        <label class="field"><span>{props.label}</span>
          <select value={props.value} onChange={(e) => void choose(e.target as HTMLSelectElement)} data-testid={props.testid}><option value="en">English</option><option value="zh">中文</option></select>
        </label>
      </div>
    );
  }
  return (
    <div class="row-fields setting">
      <label class="field"><span>{props.label}</span>
        <input type={props.kind === 'number' ? 'number' : 'text'} min={props.kind === 'number' ? min : undefined} max={props.kind === 'number' ? props.max : undefined} value={v} onInput={(e) => setV((e.target as HTMLInputElement).value)} data-testid={props.testid} />
      </label>
      <Button disabled={v === props.value || !valid} onClick={() => props.onSave(v)} testid={props.testid + '-save'}>{t('org.setup.save')}</Button>
    </div>
  );
}
