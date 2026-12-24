import { useEffect, useState } from 'react';
import { fmtDate, fmtSize, previewKind } from '@/lib/format';
import type { FileItem } from '@/lib/types';
import { Empty } from './common';
import { modal } from './dialogs';

const TEXT_LIMIT = 262144;

export const PREVIEW_BOX = 'grid min-h-40 place-items-center overflow-hidden rounded-sm bg-surface-2';

function Archive({ url }: { url: string }) {
  const [text, setText] = useState('Loading…');
  useEffect(() => {
    const ctl = new AbortController();
    fetch(url + '&archive=1', { signal: ctl.signal }).then(async r => {
      const entries = await r.json();
      setText(r.ok ? entries.join('\n') || 'Empty archive' : entries.error);
    }).catch(() => { if (!ctl.signal.aborted) setText('Could not read ZIP directory.'); });
    return () => ctl.abort();
  }, [url]);
  return <pre className="max-h-[72vh] w-full overflow-auto p-3 text-sm">{text}</pre>;
}

function TextPreview({ url, size }: { url: string; size: number }) {
  const [text, setText] = useState('Loading…');
  useEffect(() => {
    const ctl = new AbortController();
    fetch(url, { headers: { Range: `bytes=0-${TEXT_LIMIT - 1}` }, signal: ctl.signal })
      .then((r) => r.text())
      .then((t) => setText(t + (size > TEXT_LIMIT ? '\n\n… (truncated, download to see the whole file)' : '')))
      .catch(() => { if (!ctl.signal.aborted) setText('Could not load preview.'); });
    return () => ctl.abort();
  }, [url, size]);
  return <pre className="max-h-[72vh] w-full overflow-auto p-3 font-mono text-sm leading-[1.55] break-words whitespace-pre-wrap">{text}</pre>;
}

export function previewDialog(f: Pick<FileItem, 'name' | 'mime' | 'size' | 'created_at'>, url: string, watermark?: string) {
  const kind = previewKind(f);
  const inline = url + (url.includes('?') ? '&' : '?') + 'inline=1';
  let content;
  if (kind === 'image') content = <img className="max-h-[72vh] max-w-full" src={inline} alt={f.name} />;
  else if (kind === 'video') content = <video className="block max-h-[72vh] max-w-full" src={inline} controls autoPlay />;
  else if (kind === 'audio') content = <audio className="my-10 w-[90%]" src={inline} controls autoPlay />;
  else if (kind === 'pdf') content = <iframe className="h-[72vh] w-full border-0 bg-white" src={inline} title={f.name} />;
  else if (kind === 'zip') content = <Archive url={inline} />;
  else if (kind === 'text') content = <TextPreview url={inline} size={f.size} />;
  else content = <Empty className="p-[30px]" title="No preview for this file type"><p>{f.mime}</p></Empty>;
  modal({
    title: f.name,
    size: kind ? 'preview' : undefined,
    children: (
      <>
        <div className={'relative ' + PREVIEW_BOX}>{content}
          {watermark && (kind === 'pdf' || kind === 'text') && <div aria-hidden className="pointer-events-none absolute inset-0 flex flex-col items-center justify-around overflow-hidden select-none">
            {[0,1,2].map(i => <span key={i} className="-rotate-12 text-center text-2xl font-bold break-all text-black/30 [text-shadow:0_0_3px_white]">{watermark}</span>)}
          </div>}
        </div>
        <div className="flex items-center gap-2 text-sm text-fg-2"><span className="min-w-0 flex-1">{`${fmtSize(f.size)} · added ${fmtDate(f.created_at)}`}</span></div>
      </>
    ),
    actions: [{ label: 'Close' }, { label: 'Download', primary: true, onClick: () => { location.href = url; } }],
  });
}
