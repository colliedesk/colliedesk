import { render, screen } from '@testing-library/react';
import { afterEach, expect, test } from 'vitest';
import { FilterChips } from './filter-chips';

afterEach(() => sessionStorage.clear());

const back = (result: string) => {
  const page = render(<FilterChips query={{ result }} tags={[]} agents={[]} timezone="UTC" />);
  const href = screen.getByRole('link', { name: 'Back to Reports' }).getAttribute('href');
  page.unmount();
  return href;
};
const snapshot = '11111111-1111-4111-8111-111111111111';

test('Back to Reports returns to the view the number was opened on', () => {
  expect(back(`${snapshot}:history.repeat`)).toBe('/results?view=history');
  expect(back(`${snapshot}:30d.volume`)).toBe('/results?view=numbers');
  expect(back(`${snapshot}:7d.volume`)).toBe('/results?window=7d');
  // "In your history" opens 30-day numbers too.
  sessionStorage.setItem('colliedesk.results-view', 'history');
  expect(back(`${snapshot}:30d.first_response`)).toBe('/results?view=history');
});
