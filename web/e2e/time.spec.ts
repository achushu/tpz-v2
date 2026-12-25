// How far a routine is outside its time limits (6.7), without a browser: the
// seconds the head judge reads under the timer and finds in the time deduction
// agree with the clock above them.
import { test, expect } from '@playwright/test';
import { formatClock, secondsOutside } from '../shared/time';

const minimum = 80000;
const maximum = 95000;

/** The clock and the seconds for a routine of ms milliseconds, limited to 1m20s to 1m35s. */
const at = (ms: number) => [formatClock(ms), secondsOutside({
  Under: Math.max(0, minimum - ms) * 1e6, Over: Math.max(0, ms - maximum) * 1e6, Periods: 0, Per: 0, Reason: '',
})];

test('the seconds over or under are the difference between the clock and the limit', () => {
  expect(at(95840)).toEqual(['1:35.8', 0.8]);
  expect(at(95800)).toEqual(['1:35.8', 0.8]);
  expect(at(95899)).toEqual(['1:35.8', 0.8]);
  expect(at(97040)).toEqual(['1:37.0', 2]);
  expect(at(79240)).toEqual(['1:19.2', 0.8]);
  expect(at(79200)).toEqual(['1:19.2', 0.8]);
  expect(at(4700)).toEqual(['0:04.7', 75.3]);
});

test('a routine outside its limits by less than a tenth is outside by a tenth', () => {
  expect(at(95040)).toEqual(['1:35.0', 0.1]);
  expect(at(79960)).toEqual(['1:19.9', 0.1]);
});
