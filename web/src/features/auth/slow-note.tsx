import { useEffect, useState } from 'react';
import { signInMessages } from './sign-in-messages';

// slowLoadAfterMs, not imported: it would add to the first load (as in cloud-sign-in-start.tsx).
const slowAfterMs = 5_000;

// SlowNote says a wait goes on once it is no longer normal. Its line is on the page, empty, from the start, so a
// screen reader reads the words when they come.
export function SlowNote({ waiting }: { waiting: boolean }) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    if (!waiting) return undefined;
    const timer = window.setTimeout(() => setSlow(true), slowAfterMs);
    return () => { window.clearTimeout(timer); setSlow(false); };
  }, [waiting]);
  return <p className="slow-note" aria-live="polite">{slow && signInMessages.stillWorking}</p>;
}
