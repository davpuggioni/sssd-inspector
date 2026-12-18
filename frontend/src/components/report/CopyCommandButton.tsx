// CopyCommandButton — copies one long next-step command without manual
// selection, and briefly confirms the result to the user.
import { useEffect, useRef, useState } from 'react';
import { copyText } from '../../utils/clipboard';

export interface CopyCommandButtonProps {
  command: string;
}

export function CopyCommandButton({ command }: CopyCommandButtonProps) {
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle');
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => () => window.clearTimeout(timer.current), []);

  const onCopy = async () => {
    try {
      await copyText(command);
      setState('copied');
    } catch {
      setState('failed');
    }
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setState('idle'), 1500);
  };

  const label = state === 'copied' ? 'Copied' : state === 'failed' ? 'Copy failed' : 'Copy';
  return (
    <button
      type="button"
      className="copy-command-button"
      aria-label={`Copy command: ${command}`}
      title="Copy command"
      onClick={() => { void onCopy(); }}
    >
      {label}
    </button>
  );
}

export default CopyCommandButton;
