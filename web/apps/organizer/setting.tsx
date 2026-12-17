// One setting of the competition as the organizer's pages edit it: its
// label, a control of its kind holding a draft, and Save, which is enabled
// once the draft differs from what is set. A number is saved only as one: an
// emptied box is not zero, which for some settings means at once or never.
import { t } from '../../shared/i18n';
import { useDraft } from '../../shared/store';
import { Button } from '../../shared/ui';

/** Whether what was typed is a number, and no less than `min`. */
export function numberFrom(v: string, min: number): boolean {
  return v.trim() !== '' && isFinite(Number(v)) && Number(v) >= min;
}

export function Setting(props: { label: string; value: string; kind?: 'text' | 'number' | 'toggle' | 'lang'; /** The least a number may be, 0 unless given. */ min?: number; onSave: (v: string) => void; testid: string }) {
  const [v, setV] = useDraft(props.value);
  const min = props.min || 0;
  const valid = props.kind !== 'number' || numberFrom(v, min);
  return (
    <div class="row-fields setting">
      <label class="field"><span>{props.label}</span>
        {props.kind === 'toggle' ? (
          <select value={v} onChange={(e) => setV((e.target as HTMLSelectElement).value)} data-testid={props.testid}><option value="on">on</option><option value="off">off</option></select>
        ) : props.kind === 'lang' ? (
          <select value={v} onChange={(e) => setV((e.target as HTMLSelectElement).value)} data-testid={props.testid}><option value="en">English</option><option value="zh">中文</option></select>
        ) : (
          <input type={props.kind === 'number' ? 'number' : 'text'} min={props.kind === 'number' ? min : undefined} value={v} onInput={(e) => setV((e.target as HTMLInputElement).value)} data-testid={props.testid} />
        )}
      </label>
      <Button disabled={v === props.value || !valid} onClick={() => props.onSave(v)} testid={props.testid + '-save'}>{t('org.setup.save')}</Button>
    </div>
  );
}
