import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterEach, beforeEach } from 'vitest';
import { knowPermissions } from './api/client';

afterEach(cleanup);
// No session is known until a test answers GET /api/v1/auth/me: reads then go out as the test expects.
beforeEach(() => knowPermissions(null));

// The browser's clock reads UTC here, as on CI, whatever zone the machine running the tests is in: a stamp
// names its timezone when it differs from the browser's, so the tests must not depend on the host.
process.env.TZ = 'UTC';

// Every test starts on the same day: a stamp leaves the year out when it is this year's, so the ones that
// expect "Dec 17" failed from January on. The clock still runs, and a test that sets its own time keeps it.
const RealDate = Date;
const realNow = RealDate.now.bind(RealDate);
const shift = RealDate.parse('2026-12-31T12:00:00Z') - realNow();
class TestDate extends RealDate {
  constructor(...args: unknown[]) {
    super(...((args.length === 0 ? [realNow() + shift] : args) as [number]));
  }

  static override now() { return realNow() + shift; }
}
const startOnTheTestDay = () => { globalThis.Date = TestDate as DateConstructor; };
startOnTheTestDay();
// Again before each test: vi.useRealTimers puts the machine's clock back.
beforeEach(startOnTheTestDay);
