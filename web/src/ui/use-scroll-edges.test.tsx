import { fireEvent, render, screen } from '@testing-library/react';
import { useRef } from 'react';
import { afterEach, expect, test } from 'vitest';
import { useScrollEdges } from './use-scroll-edges';

const sizes = { scrollWidth: 300, clientWidth: 100 };
const restore: (() => void)[] = [];
function sized() {
  for (const key of ['scrollWidth', 'clientWidth'] as const) {
    const before = Object.getOwnPropertyDescriptor(HTMLElement.prototype, key);
    Object.defineProperty(HTMLElement.prototype, key, { configurable: true, get: () => sizes[key] });
    restore.push(() => (before ? Object.defineProperty(HTMLElement.prototype, key, before) : undefined));
  }
}
afterEach(() => { restore.splice(0).forEach((undo) => undo()); sizes.scrollWidth = 300; sizes.clientWidth = 100; });

function Strip({ items = ['a', 'b'] }: { items?: string[] }) {
  const ref = useRef<HTMLDivElement>(null);
  const { edges, measure } = useScrollEdges(ref, items.join('|'));
  return <div ref={ref} data-testid="strip" data-start={edges.start || undefined} data-end={edges.end || undefined} data-over={edges.over || undefined} onScroll={measure}>
    {items.map((item) => <span key={item}>{item}</span>)}
  </div>;
}

test('a strip wider than its place has more at the end, then at the start once scrolled to its end', () => {
  sized();
  render(<Strip />);
  const strip = screen.getByTestId('strip');
  expect(strip).toHaveAttribute('data-end');
  expect(strip).toHaveAttribute('data-over');
  expect(strip).not.toHaveAttribute('data-start');
  strip.scrollLeft = 200;
  fireEvent.scroll(strip);
  expect(strip).toHaveAttribute('data-start');
  expect(strip).not.toHaveAttribute('data-end');
  strip.scrollLeft = 100;
  fireEvent.scroll(strip);
  expect(strip).toHaveAttribute('data-start');
  expect(strip).toHaveAttribute('data-end');
});

test('a strip that fits, or overflows by a rounding pixel, has no edge', () => {
  sized();
  sizes.scrollWidth = 101;
  render(<Strip />);
  const strip = screen.getByTestId('strip');
  expect(strip).not.toHaveAttribute('data-end');
  expect(strip).not.toHaveAttribute('data-start');
  expect(strip).not.toHaveAttribute('data-over');
});

test('the strip and every item in it are observed, again when the items change', () => {
  const observed: Element[] = [];
  const before = globalThis.ResizeObserver;
  globalThis.ResizeObserver = class { observe(target: Element) { observed.push(target); } unobserve() {} disconnect() {} } as unknown as typeof ResizeObserver;
  restore.push(() => { globalThis.ResizeObserver = before; });
  const view = render(<Strip />);
  view.rerender(<Strip items={['a', 'b', 'c']} />);
  expect(observed).toContain(screen.getByTestId('strip'));
  expect(observed).toContain(screen.getByText('c'));
});
