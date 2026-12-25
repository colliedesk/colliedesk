import { useId, useState } from 'react';
import { InvalidRequestError } from '../../api/client';
import { HelpTip } from '../../ui/help-tip';
import { editable } from './article-draft';
import { kbApi, visibilitySchema } from './kb-api';
import type { KBArticle, KBVisibility } from './kb-api';
import { visibilityMessages as v } from './visibility-messages';
import { VisibilityWarning } from './visibility-warning';

// "Who can see this" in the editor's side column. A saved article applies a choice at once and adds no version,
// so an edit in progress stays; raising it on a published article may be refused (approval_required, or the
// permission to publish), and the server's message says why. A new article keeps the choice until it is created.

interface ArticleVisibilityProps {
  headingId: string;
  // A saved article: the change goes to the server and onChanged gets the answer and a notice.
  article?: KBArticle;
  onChanged?: (article: KBArticle, notice: string) => void;
  // A new article: the choice is held by the editor and sent on create.
  value?: KBVisibility;
  onChoose?: (visibility: KBVisibility) => void;
}

// Signed-in customers and help chat only mix into agents only: the collection named carries one, and the article
// itself or a second collection (also) the other.
type From = NonNullable<KBArticle['visibility_from']>;
function becauseOf(own: KBVisibility, from: From, also: From | null, effective?: KBVisibility) {
  if (also) return v.mixedCollections(from.visibility, from.name, also.visibility, also.name);
  if (effective === 'agents' && from.visibility !== 'agents' && own !== 'everyone' && own !== from.visibility) return v.mixed(own, from.visibility, from.name);
  return v.because(from.visibility, from.name);
}

export function ArticleVisibilityBox({ headingId, article, onChanged, value, onChoose }: ArticleVisibilityProps) {
  const name = useId();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  const chosen = article?.visibility ?? value ?? 'everyone';
  const from = article?.visibility_from;
  // What keeps it from more people than its own choice: a collection's narrower choice, or signed-in customers and
  // help chat only together (its own and a collection's, or two collections'), which leave only the team.
  const because = from && becauseOf(chosen, from, article?.visibility_from_also ?? null, article?.effective_visibility);
  const choose = async (visibility: KBVisibility) => {
    if (visibility === chosen || busy) return;
    setProblem(undefined);
    if (!article) { onChoose?.(visibility); return; }
    setBusy(true);
    try {
      const changed = await kbApi.updateArticle(article.id, { updated_at: editable(article).updated_at, visibility });
      onChanged?.(changed, v.done[changed.effective_visibility]);
    } catch (error) {
      setProblem(error instanceof InvalidRequestError ? error.message : v.failed);
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="kb-side-box kb-visibility-box">
      <h3 id={headingId}>{v.heading}</h3>
      <div role="radiogroup" aria-labelledby={headingId} aria-busy={busy || undefined}>
        {visibilitySchema.options.map((option) => option === 'signed_in'
          // Its tip sits after the name yet outside both labels, so the radio's name stays its name and line.
          ? <div key={option} className="kb-visibility-row">
            <input type="radio" id={`${name}-${option}`} name={name} value={option} checked={chosen === option} onChange={() => void choose(option)} />
            <span className="kb-visibility-name"><label htmlFor={`${name}-${option}`}><strong>{v.names[option]}</strong></label>
              <HelpTip label={v.names[option]} text={v.signedInTip} link={v.signedInDocs} /></span>
            <label htmlFor={`${name}-${option}`} className="muted-copy">{v.lines[option]}</label>
          </div>
          : <label key={option} className="kb-visibility-option">
            <input type="radio" name={name} value={option} checked={chosen === option} onChange={() => void choose(option)} />
            <span><strong>{v.names[option]}</strong><small className="muted-copy">{v.lines[option]}</small></span>
          </label>)}
        {because && <p className="kb-side-status">{because}</p>}
      </div>
      {article && <VisibilityWarning warning={article.visibility_warning} helpCenterId={article.visibility_warning_help_center_id} />}
      {problem && <small role="alert" className="error-copy">{problem}</small>}
    </section>
  );
}
