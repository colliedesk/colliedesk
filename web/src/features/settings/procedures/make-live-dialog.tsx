import { useId, useState } from 'react';
import type { AIProcedure } from '../../../api/ai-procedures';
import { Dialog } from '../../../ui/dialog';
import { InfoIcon, SearchIcon, SparklesIcon, TriangleAlertIcon, UserIcon } from '../../../ui/icons';
import { procedureMessages as m } from './procedure-messages';
import { problemText } from './procedure-problem';

export interface MakeLiveProps {
  name: string;
  // The version that would go live, the one live now, and the last try on past conversations.
  version: number;
  liveVersion: number | null;
  replay: AIProcedure['last_replay'];
  liveCount: number;
  // Unknown until Lookups is read: what changes is then said anyway.
  allowedTools?: number;
  auto: boolean;
  // A suggestion nobody has made live: the person ticks that they read it.
  needsConfirm?: boolean;
  onCancel: () => void;
  onTry?: () => void;
  // Resolves once it is live; a refusal is said in the dialog.
  onConfirm: () => Promise<void>;
}

// Fewer scored conversations than this say nothing about a procedure, as in the report's By procedure.
const enoughScored = 10;
// How much a try says about a version: nothing when it was another version, too little when AI chose it for no
// conversation or too few were scored.
export function tryOf(replay: AIProcedure['last_replay'], version: number): 'untried' | 'unused' | 'few' | 'tried' {
  if (!replay || replay.version !== version) return 'untried';
  if (replay.used_for === 0) return 'unused';
  return replay.scored < enoughScored ? 'few' : 'tried';
}

// What making a procedure live changes, said before it happens.
export function MakeLiveDialog({ name, version, liveVersion, replay, liveCount, allowedTools, auto, needsConfirm, onCancel, onTry, onConfirm }: MakeLiveProps) {
  const listId = useId();
  const [read, setRead] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  const first = liveCount === 0;
  const tried = tryOf(replay, version);
  const confirm = async () => {
    setBusy(true);
    setProblem(undefined);
    try {
      await onConfirm();
    } catch (error) {
      setProblem(problemText(error));
      setBusy(false);
    }
  };
  return (
    <Dialog alert title={liveVersion === null ? m.liveTitle(name) : m.liveAgainTitle(version, name)} onClose={onCancel} closeLabel={m.cancel} className="ai-dialog"
      footer={<>
        <button type="button" className="ghost" autoFocus onClick={onCancel}>{m.cancel}</button>
        {tried !== 'tried' && onTry && <button type="button" onClick={onTry}>{m.tryFirst}</button>}
        <button type="button" className="primary-action" disabled={busy || (needsConfirm && !read)} onClick={() => void confirm()}>{busy ? m.makingLive : m.makeLive}</button>
      </>}>
      {/* The dialog is described by what making it live changes. */}
      <ul className="pr-facts" id={listId} ref={(node) => node?.closest('[role="alertdialog"]')?.setAttribute('aria-describedby', listId)}>
        <li><SparklesIcon /><span>{liveVersion === null ? m.factNext : m.factAgain(version, liveVersion)}</span></li>
        {first && <li><UserIcon /><span>{m.factPerson}</span></li>}
        {first && allowedTools !== 0 && <li><SearchIcon /><span><b>{m.factLookups}</b> {m.factLookupsRest}</span></li>}
        {first && auto && <li><InfoIcon /><span>{m.factAuto}</span></li>}
        {tried !== 'tried' && <li><TriangleAlertIcon /><span>{(tried === 'few' ? m.factFew : tried === 'unused' ? m.factUnused : m.factUntried)(version)}</span></li>}
      </ul>
      {needsConfirm && <label className="check-row"><input type="checkbox" checked={read} onChange={(event) => setRead(event.target.checked)} /><span>{m.confirmRead}</span></label>}
      {problem && <p role="alert" className="error-copy">{problem}</p>}
    </Dialog>
  );
}
