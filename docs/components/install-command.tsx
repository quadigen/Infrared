'use client';

import { useState } from 'react';
import { Check, Copy, Terminal } from 'lucide-react';

const commands = {
  windows: 'irm https://raw.githubusercontent.com/quadigen/Infrared/main/install.ps1 | iex',
  unix: 'curl -fsSL https://raw.githubusercontent.com/quadigen/Infrared/main/install.sh | sh',
} as const;

type Platform = keyof typeof commands;

export function InstallCommand() {
  const [platform, setPlatform] = useState<Platform>('windows');
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'error'>('idle');
  const command = commands[platform];

  async function copyCommand() {
    try {
      await navigator.clipboard.writeText(command);
      setCopyState('copied');
    } catch {
      setCopyState('error');
    }

    window.setTimeout(() => setCopyState('idle'), 2000);
  }

  function changePlatform(nextPlatform: Platform) {
    setPlatform(nextPlatform);
    setCopyState('idle');
  }

  const windowsTabClass =
    platform === 'windows'
      ? 'bg-card text-foreground shadow-sm'
      : 'text-muted-foreground hover:text-foreground';
  const unixTabClass =
    platform === 'unix'
      ? 'bg-card text-foreground shadow-sm'
      : 'text-muted-foreground hover:text-foreground';

  return (
    <div className="w-full max-w-2xl rounded-2xl border bg-card/90 p-4 text-left shadow-xl shadow-black/[0.04] backdrop-blur sm:p-5">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-[0.2em] text-primary">
            <Terminal className="size-4" aria-hidden="true" />
            Quick install
          </div>
          <p className="mt-1 text-sm text-muted-foreground">
            Choose your terminal and copy the install command.
          </p>
        </div>

        <div
          className="inline-flex rounded-lg border bg-muted/70 p-1"
          role="group"
          aria-label="Choose your operating system"
        >
          <button
            type="button"
            aria-pressed={platform === 'windows'}
            onClick={() => changePlatform('windows')}
            className={'rounded-md px-3 py-1.5 text-xs font-medium transition-colors ' + windowsTabClass}
          >
            Windows
          </button>
          <button
            type="button"
            aria-pressed={platform === 'unix'}
            onClick={() => changePlatform('unix')}
            className={'rounded-md px-3 py-1.5 text-xs font-medium transition-colors ' + unixTabClass}
          >
            Linux / macOS
          </button>
        </div>
      </div>

      <div className="mt-4 flex min-w-0 items-center gap-3 rounded-xl border bg-background px-3 py-3 sm:px-4">
        <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-xs text-foreground sm:text-sm">
          {command}
        </code>
        <button
          type="button"
          onClick={copyCommand}
          className="inline-flex shrink-0 items-center gap-2 rounded-lg bg-primary px-3 py-2 text-xs font-semibold text-primary-foreground transition-opacity hover:opacity-85 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
          aria-label="Copy install command"
        >
          {copyState === 'copied' ? (
            <Check className="size-3.5" aria-hidden="true" />
          ) : (
            <Copy className="size-3.5" aria-hidden="true" />
          )}
          {copyState === 'copied' ? 'Copied' : 'Copy'}
        </button>
      </div>

      <p className="mt-3 text-xs text-muted-foreground" role="status" aria-live="polite">
        {copyState === 'copied'
          ? 'Install command copied to your clipboard.'
          : copyState === 'error'
            ? 'Clipboard access failed. Select the command and copy it manually.'
            : platform === 'windows'
              ? 'Run this in PowerShell.'
              : 'Run this in a terminal. The same command works in Termux on ARM64.'}
      </p>
    </div>
  );
}
