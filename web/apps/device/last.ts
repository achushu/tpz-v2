// The last judge of a panel (7.13): when every other position of the panel has
// submitted, a checklist by marking every element, Submit pulses for the judge it waits for, five seconds after that
// became so. The server says who is last (`last_to_submit`), and nothing of
// what the others gave; the device counts the five seconds from when it first
// sees it, so a page loaded again counts anew.
//
// It does not pulse while the routine's timer runs: a judge is not hurried
// during a performance because the others were early. What else a screen waits
// for (a mark without a code, a score on its way) is the screen's own.
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import type { Routine } from '../../shared/types';

const delayMs = 5000;

/** Whether the routine's timer runs. */
export function isTiming(routine: Routine): boolean {
  return !!(routine.timer && routine.timer.start && !routine.timer.stop);
}

/** The title of a Submit that is to pulse, undefined while it is not. */
export function useLastToSubmit(routine: Routine): string | undefined {
  const last = !!routine.last_to_submit;
  const [due, setDue] = useState(false);
  useEffect(() => {
    setDue(false);
    if (!last) return;
    const id = window.setTimeout(() => setDue(true), delayMs);
    return () => window.clearTimeout(id);
  }, [routine.entry, last]);
  return last && due && !isTiming(routine) ? t('shell.last-judge') : undefined;
}
