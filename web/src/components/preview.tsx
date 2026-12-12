import { useEffect, useState } from 'react';
import { fmtDate, fmtSize, previewKind } from '@/lib/format';
import type { FileItem } from '@/lib/types';
import { Empty } from './common';
import { modal } from './dialogs';

const TEXT_LIMIT = 262144;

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
  return <pre>{text}</pre>;
}

export function previewDialog(f: Pick<FileItem, 'name' | 'mime' | 'size' | 'created_at'>, url: string) {
  const kind = previewKind(f);
  const inline = url + (url.includes('?') ? '&' : '?') + 'inline=1';
  let content;
  if (kind === 'image') content = <img src={inline} alt={f.name} />;
  else if (kind === 'video') content = <video src={inline} controls autoPlay />;
  else if (kind === 'audio') content = <audio src={inline} controls autoPlay style={{ width: '90%', margin: '40px 0' }} />;
  else if (kind === 'pdf') content = <iframe src={inline} title={f.name} />;
  else if (kind === 'text') content = <TextPreview url={inline} size={f.size} />;
  else content = <Empty title="No preview for this file type"><p>{f.mime}</p></Empty>;
  modal({
    title: f.name,
    size: kind ? 'preview' : undefined,
    children: (
      <>
        <div className="preview-box">{content}</div>
        <div className="row small muted"><span className="grow">{`${fmtSize(f.size)} · added ${fmtDate(f.created_at)}`}</span></div>
      </>
    ),
    actions: [{ label: 'Close' }, { label: 'Download', primary: true, onClick: () => { location.href = url; } }],
  });
}
