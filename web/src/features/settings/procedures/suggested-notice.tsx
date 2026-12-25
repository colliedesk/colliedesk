import { useId, useState } from 'react';
import type { AIProcedure } from '../../../api/ai-procedures';
import { formatDay } from '../../../lib/format-date';
import { InfoIcon } from '../../../ui/icons';
import { Sheet } from '../../../ui/sheet';
import { procedureMessages as m } from './procedure-messages';

// At the head of a suggestion nobody has made live: where it came from, and what it repeats that a person must check.
export function SuggestedNotice({ procedure, timezone }: { procedure: AIProcedure; timezone: string }) {
  const [open, setOpen] = useState(false);
  const checkId = useId();
  const sources = procedure.source_conversations;
  return <>
    <div className="notice notice-plain" role="note"><InfoIcon />
      <span><strong>{m.writtenFrom(sources.length)}</strong> {m.readEvery}</span>
      {sources.length > 0 && <div className="notice-actions"><button type="button" onClick={() => setOpen(true)}>{m.showThe(sources.length)}</button></div>}
    </div>
    {procedure.warnings.length > 0 && <div className="pr-check" role="group" aria-labelledby={checkId}>
      <p><b id={checkId}>{m.checkTitle}</b> {m.checkLead}</p>
      <ul>{procedure.warnings.map((warning) => <li key={`${warning.kind}:${warning.value}`}>{warning.value} <small>({m.warningKind[warning.kind]})</small></li>)}</ul>
    </div>}
    {open && <Sheet title={m.sourcesTitle(procedure.name, sources.length)} onClose={() => setOpen(false)} closeLabel={m.close}
      footer={<><span /><button type="button" onClick={() => setOpen(false)}>{m.done}</button></>}>
      <p className="muted-copy">{m.sourcesLead}</p>
      {/* The subject is the customer's words: it is withheld from a person who may not read conversations. */}
      <ul className="pr-behind">{sources.map((source) => <li key={source.conversation_id}>
        {source.subject !== null && <a href={`/conversations/${source.conversation_id}`}>{source.subject}</a>}
        <small>{`#${source.number} · ${formatDay(source.resolved_at, timezone)}`}</small>
      </li>)}</ul>
    </Sheet>}
  </>;
}
