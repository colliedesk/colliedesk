import { useCallback, useEffect, useState } from 'react';
import type { RefObject } from 'react';

export interface ScrollEdges { start: boolean; end: boolean; over: boolean }

// useScrollEdges measures a strip that slides sideways (a row of tabs, a wide table): whether more hides past its
// start or its end (that edge fades) and whether it overflows at all. A rounding pixel is not more. The strip and
// each of its children are observed, so a label or a count that changes width moves the edge too; shape names
// what is drawn, so new children are observed anew. Call measure on the strip's scroll.
export function useScrollEdges(ref: RefObject<HTMLElement | null>, shape: string) {
  const [edges, setEdges] = useState<ScrollEdges>({ start: false, end: false, over: false });
  const measure = useCallback(() => {
    const strip = ref.current;
    if (!strip) return;
    const next = { start: strip.scrollLeft > 1, end: strip.scrollLeft + strip.clientWidth < strip.scrollWidth - 1, over: strip.scrollWidth > strip.clientWidth + 1 };
    setEdges((now) => (now.start === next.start && now.end === next.end && now.over === next.over ? now : next));
  }, [ref]);
  useEffect(() => {
    const strip = ref.current;
    if (!strip) return undefined;
    measure();
    const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(measure);
    observer?.observe(strip);
    for (const child of strip.children) observer?.observe(child);
    return () => observer?.disconnect();
  }, [ref, measure, shape]);
  return { edges, measure };
}
