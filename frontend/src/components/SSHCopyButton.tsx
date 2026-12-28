import React, { useEffect, useRef, useState } from 'react';
import type { Theme } from '../hooks/useTheme';

interface SSHCopyButtonProps {
  text: string;
  label: string;
  buttonLabel: string;
  pasteTarget?: string;
  theme: Theme;
  secondary?: boolean;
}

const SSHCopyButton: React.FC<SSHCopyButtonProps> = ({
  text, label, buttonLabel, pasteTarget = 'your local terminal', theme, secondary = false,
}) => {
  const [status, setStatus] = useState('');
  const [fallbackVisible, setFallbackVisible] = useState(false);
  const fallbackRef = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    if (fallbackVisible) {
      fallbackRef.current?.focus();
      fallbackRef.current?.select();
    }
  }, [fallbackVisible]);

  const copyText = async () => {
    try {
      if (!navigator.clipboard?.writeText) throw new Error('Clipboard is unavailable');
      await navigator.clipboard.writeText(text);
      setFallbackVisible(false);
      setStatus(`${label} copied. Paste it into ${pasteTarget}.`);
    } catch {
      fallbackRef.current?.focus();
      fallbackRef.current?.select();
      setFallbackVisible(true);
      setStatus(`The ${label.toLowerCase()} is selected. Press Ctrl+C or Command+C to copy it.`);
    }
  };

  return (
    <div className="ssh-copy-control">
      <button
        className={`ssh-copy-button${secondary ? ' ssh-copy-secondary' : ''}`}
        type="button"
        onClick={() => void copyText()}
        style={{
          borderColor: theme.prompt,
          color: secondary ? theme.prompt : theme.background,
          backgroundColor: secondary ? 'transparent' : theme.prompt,
        }}
      >
        {buttonLabel}
      </button>
      {fallbackVisible && (
        <label className="ssh-copy-fallback">
          Manual copy
          <textarea
            ref={fallbackRef}
            value={text}
            readOnly
            rows={Math.min(5, Math.max(2, text.split('\n').length))}
            onFocus={event => event.currentTarget.select()}
          />
        </label>
      )}
      <div className="ssh-copy-status" role="status" aria-live="polite">{status}</div>
    </div>
  );
};

export default SSHCopyButton;
