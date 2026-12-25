import { Fragment, useLayoutEffect, useRef } from 'react';
import type { ReactNode, Ref } from 'react';
import { CheckCircleIcon, TriangleAlertIcon } from '../../../ui/icons';
import './conversation-fields.css';

// What stops a resolve, said the same way in the details, above the reply box and under the bulk bar: a warning mark,
// the words, then the way on. The card keeps the height it first had, so its buttons never move while the words shorten.
export function StopCard({ ready = false, children, actions, cardRef }: { ready?: boolean; children: ReactNode; actions?: ReactNode; cardRef?: Ref<HTMLDivElement> }) {
  const card = useRef<HTMLDivElement | null>(null);
  useLayoutEffect(() => {
    const node = card.current;
    if (node?.offsetHeight) node.style.minHeight = `${node.offsetHeight}px`;
  }, []);
  return <div className="cf-stop" data-ready={ready || undefined} ref={(node) => {
    card.current = node;
    if (typeof cardRef === 'function') cardRef(node); else if (cardRef) cardRef.current = node;
  }}>
    {ready ? <CheckCircleIcon /> : <TriangleAlertIcon />}
    <p role="alert" aria-live="polite">{children}</p>
    {actions && <div className="cf-stop-acts">{actions}</div>}
  </div>;
}

// "A and B" with each name in bold; past three, "A, B, C and 2 more".
export function Names({ names, joiner = 'and' }: { names: readonly string[]; joiner?: 'and' | 'or' }) {
  const shown = names.slice(0, 3);
  const more = names.length - shown.length;
  return <>{shown.map((name, at) => <Fragment key={name}>{at > 0 && (at === shown.length - 1 && more === 0 ? ` ${joiner} ` : ', ')}<b>{name}</b></Fragment>)}
    {more > 0 && ` and ${more} more`}</>;
}
