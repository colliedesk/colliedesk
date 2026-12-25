import { useRef } from 'react';
import { formatBytes } from '../../lib/format-bytes';
import { messages } from '../../messages';
import { PaperclipIcon, XIcon } from '../../ui/icons';

export interface AttachmentLimits {
  bytes: number;
  files: number;
  // warn says, without stopping the reply, that the way it leaves may refuse this many file bytes.
  warn?: { bytes: number; text: string };
}

// attachmentProblem says why the chosen files cannot be sent, so the composer warns before upload.
// Without limits (the config has not loaded) the server's 413 is the check.
export function attachmentProblem(files: File[], limits?: AttachmentLimits): string | undefined {
  if (!limits) return undefined;
  if (files.length > limits.files) return messages.attachmentsTooMany(limits.files);
  const total = files.reduce((sum, file) => sum + file.size, 0);
  return total > limits.bytes ? messages.attachmentsTooLarge(formatBytes(total), formatBytes(limits.bytes)) : undefined;
}

interface AttachmentPickerProps {
  files: File[];
  onChange: (files: File[]) => void;
  limits?: AttachmentLimits;
  disabled?: boolean;
  // A form with room (the new conversation window) names the button "Add attachment".
  labelled?: boolean;
  // The reply box draws the picker in two places (#269): its Attach button among the writing tools (part 'button',
  // named "Attach"), and the chosen files with their notes on a line above the send buttons (part 'files').
  part?: 'button' | 'files';
}

export function AttachmentPicker({ files, onChange, limits, disabled, labelled = false, part }: AttachmentPickerProps) {
  const input = useRef<HTMLInputElement>(null);
  const problem = attachmentProblem(files, limits);
  const total = files.reduce((sum, file) => sum + file.size, 0);
  const warning = !problem && limits?.warn && total > limits.warn.bytes ? limits.warn.text : undefined;
  return (
    <div className="composer-attachments">
      {part !== 'files' && <>
      <input ref={input} type="file" multiple hidden tabIndex={-1} aria-label={messages.attachFiles} disabled={disabled} onChange={(event) => {
        onChange([...files, ...Array.from(event.target.files ?? [])]);
        // The same file can be chosen again after it was removed.
        event.target.value = '';
      }} />
      {part === 'button' ? <button type="button" className="attach-button" disabled={disabled} aria-label={messages.attach} data-tip={messages.attachTip} onClick={() => input.current?.click()}>
        <PaperclipIcon /><span className="tool-label">{messages.attach}</span></button>
      : <button type="button" className={labelled ? 'attach-button attach-button-labelled' : 'attach-button'} disabled={disabled} data-tip={messages.addAttachment}
        aria-label={messages.addAttachment} onClick={() => input.current?.click()}>
        <PaperclipIcon />{labelled && <span>{messages.addAttachment}</span>}
      </button>}
      </>}
      {part !== 'button' && files.length > 0 && (
        <ul className="composer-files" aria-label={messages.filesToSend}>
          {files.map((file, position) => (
            <li key={`${file.name}-${position}`}>
              <PaperclipIcon /><span>{file.name}</span><span className="attachment-size">{formatBytes(file.size)}</span>
              <button type="button" aria-label={messages.removeFile(file.name)} title={messages.removeFile(file.name)} onClick={() => onChange(files.filter((_, index) => index !== position))}><XIcon /></button>
            </li>
          ))}
        </ul>
      )}
      {part !== 'button' && problem && <p role="alert" className="composer-attachments-problem">{problem}</p>}
      {part !== 'button' && warning && <p role="status" className="composer-attachments-warning">{warning}</p>}
    </div>
  );
}
