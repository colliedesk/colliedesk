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

// The clock starts at one moment of 2026 in every test file, and runs from there. Fixtures are dated in 2026, and a
// date shows its year only when that is not this one ("Nov 29", then "Nov 29, 2026"): on the real clock, tests that
// read a date fail from the first of January. A test of another moment sets its own (vi.setSystemTime).
const RealDate = Date;
const behind = RealDate.now() - RealDate.UTC(2026, 11, 30, 12);
class TestDate extends RealDate {
  constructor(...parts: unknown[]) {
    if (parts.length === 0) super(RealDate.now() - behind);
    else super(...(parts as [number]));
  }

  static now() { return RealDate.now() - behind; }
}
globalThis.Date = new Proxy(TestDate, { apply: () => new TestDate().toString() }) as unknown as DateConstructor;
