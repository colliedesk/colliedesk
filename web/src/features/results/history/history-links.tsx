import type { ReactNode } from 'react';

// A count opens the inbox on the conversations it counts, in any status.
export function CountLink({ result, label, className = 'history-link', children }: { result: string; label?: string; className?: string; children: ReactNode }) {
  return <a href={`/?status=all&result=${encodeURIComponent(result)}`} className={className} aria-label={label}>{children}</a>;
}

export function ProgressBar({ label, progress: { done, total } }: { label: string; progress: { done: number; total: number } }) {
  return <div className="usage-bar" role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={total} aria-valuenow={done}>
    <span style={{ width: `${total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0}%` }} />
  </div>;
}
