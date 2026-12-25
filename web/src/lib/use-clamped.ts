import { useLayoutEffect, useState } from 'react';
import type { RefObject } from 'react';

// useClamped says whether a line-clamped block hides some of its text: measured while clamped, again when its size
// changes or its text does.
export function useClamped(block: RefObject<HTMLElement | null>, open: boolean, text: string | null): boolean {
  const [clamped, setClamped] = useState(false);
  useLayoutEffect(() => {
    const node = block.current;
    if (!node || open) return;
    const measure = () => setClamped(node.scrollHeight > node.clientHeight + 1);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(measure);
    watch.observe(node);
    return () => watch.disconnect();
  }, [block, open, text]);
  return clamped;
}
