import { useLayoutEffect, useRef } from 'react';
import type { ComponentProps } from 'react';
import { Dialog } from '../ui/dialog';

// ConsoleDialog is the app's Dialog that starts on its first field (else its first footer button) rather than on the
// dialog itself: the console is used at a desk, with a keyboard.
export function ConsoleDialog(props: ComponentProps<typeof Dialog>) {
  const box = useRef<HTMLDivElement>(null);
  // Before the paint, so it comes before the Dialog's own effect, which then finds the focus inside and leaves it.
  useLayoutEffect(() => {
    const form = box.current?.querySelector<HTMLFormElement>('form');
    if (!form || form.contains(document.activeElement)) return;
    const target = form.querySelector<HTMLElement>('.form-dialog-body :is(input, select, textarea):not(:disabled)')
      ?? form.querySelector<HTMLElement>('.form-dialog-footer button:not(:disabled)');
    target?.focus();
  }, []);
  return <div className="dialog-frame" ref={box}><Dialog {...props} /></div>;
}
