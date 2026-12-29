import { Dialog } from '../../ui/dialog';
import { sandboxMessages as m } from './sandbox-messages';
import './sandbox.css';

interface ConfirmProps {
  pending: boolean;
  failed: boolean;
  onClose: () => void;
  onConfirm: () => void;
}

// The frame of the two confirmations. While the action runs the dialog stays: Escape and Cancel do nothing, and
// the red button keeps the focus (aria-disabled, not disabled), so a failure is read where the person is.
function Confirm({ title, label, running, failure, pending, failed, onClose, onConfirm, children }: ConfirmProps & { title: string; label: string; running: string; failure: string; children: React.ReactNode }) {
  return (
    <Dialog alert title={title} closeLabel={m.cancel} className="sandbox-dialog" onClose={() => { if (!pending) onClose(); }} onSubmit={() => { if (!pending) onConfirm(); }}
      footer={<><button type="button" className="ghost" autoFocus disabled={pending} onClick={onClose}>{m.cancel}</button>
        <button type="submit" className="sandbox-danger" aria-disabled={pending || undefined}>{pending ? running : label}</button></>}>
      {children}
      {failed && !pending && <p role="alert" className="error-copy">{failure}</p>}
    </Dialog>
  );
}

export function ResetSandboxDialog(props: ConfirmProps) {
  return (
    <Confirm {...props} title={m.resetTitle} label={m.resetConfirm} running={m.resetting} failure={m.notReset}>
      <dl data-quiet="consequence">
        <div><dt>{m.lostHeading}</dt><dd>{m.lost}</dd></div>
        <div><dt>{m.keptHeading}</dt><dd>{m.kept}</dd></div>
      </dl>
    </Confirm>
  );
}

export function DeleteSandboxDialog({ workspace, ...props }: ConfirmProps & { workspace: string }) {
  return (
    <Confirm {...props} title={m.deleteTitle} label={m.deleteConfirm} running={m.deleting} failure={m.notDeleted}>
      <p data-quiet="consequence">{m.deleteBody(workspace)}</p>
    </Confirm>
  );
}
