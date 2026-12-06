import type { ReactNode } from 'react';
import { HelpTip } from '../../ui/help-tip';
import { moveStepsMessages as m } from './move-steps-messages';
import './move-steps.css';

// MoveSteps is the path off Freshdesk at the team's own pace: keep answering there while trying Colliedesk, import
// again to bring the new replies over, then forward the support email. Learn more ends the title's row; foot (the
// plan lines, when there are any) closes the card, and without it the card ends with the steps. syncing: an import keeps
// Colliedesk in sync with Freshdesk until the team switches (#98), so the steps say that instead of importing again.
export function MoveSteps({ foot, syncing = false }: { foot?: ReactNode; syncing?: boolean }) {
  return <section className="move-steps" aria-labelledby="move-steps-heading">
    <div className="move-steps-head">
      <div className="heading-with-tip"><h3 id="move-steps-heading">{m.heading}</h3><HelpTip label={m.tipLabel} text={syncing ? m.syncingTip : m.tip} /></div>
      <a href={m.learnMoreURL} target="_blank" rel="noopener noreferrer">{m.learnMore}</a>
    </div>
    <ol>{(syncing ? m.syncingSteps : m.steps).map((step) => <li key={step}>{step}</li>)}</ol>
    {foot && <div className="move-steps-foot">{foot}</div>}
  </section>;
}
