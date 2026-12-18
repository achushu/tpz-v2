// The client's clock estimate (design §6.4), without a browser: the estimator
// is given its readings, as the Go reference's tests give theirs
// (internal/clock).
import { test, expect } from '@playwright/test';
import { ClockEstimator, anchorMaxAgeMs, type ServerTime } from '../sync/sync';

const started = Date.UTC(2026, 10, 7, 9, 0, 0);

/** The server's clock when it has run for ms milliseconds. */
const server = (ms: number): ServerTime => ({ run: 'r1', mono: Math.round(ms * 1e6), wall: new Date(started + ms).toISOString() });

test('the anchor with the least round trip is kept, but not for longer than its age allows', () => {
  expect(anchorMaxAgeMs).toBe(60000);
  const clock = new ClockEstimator();
  clock.add(0, 10, server(0));
  // A worse sample does not replace a young anchor.
  clock.add(30000, 30050, server(30000));
  let now = clock.now(40000)!;
  expect(now.uncertainty).toBe(5e6);
  expect(now.mono).toBe((40000 - 5) * 1e6);
  // It replaces one that has stood for more than a minute.
  clock.add(100000, 100050, server(100000));
  now = clock.now(101000)!;
  expect(now.uncertainty).toBe(25e6);
  expect(now.mono).toBe((101000 - 25) * 1e6);
  // And a better one replaces that with the next heartbeat.
  clock.add(103000, 103004, server(103000));
  expect(clock.now(104000)!.uncertainty).toBe(2e6);
});

test('a device whose timer runs fast is not seconds out by the evening', () => {
  // The tablet's timer gains 100 parts in a million on the server's: 3.6 s in
  // ten hours. Its first heartbeat was the quickest of the day, so no later
  // sample has a round trip as short, and none lost its answer.
  const gain = 1 + 100e-6;
  const serverAt = (deviceMs: number) => deviceMs / gain;
  const clock = new ClockEstimator();
  const day = 10 * 3600 * 1000;
  for (let send = 0; send <= day; send += 3000) {
    const rtt = send === 0 ? 2 : 10;
    clock.add(send, send + rtt, server(serverAt(send + rtt / 2)));
  }
  const at = day + 1500;
  const wrongBy = Math.abs(clock.now(at)!.mono / 1e6 - serverAt(at));
  // A minute's gain is 6 ms; with the one anchor of the morning it was 3.6 s.
  expect(wrongBy).toBeLessThan(10);
});
