import { useEffect, useState } from 'react';
import { copyText, fail, useTitle } from '@/components/common';
import { Button } from '@/components/ui/button';
import { api } from '@/lib/api';
import { baseURL } from '@/lib/store';
import { card, pageHead } from '@/lib/styles';
import { uploadToSlot } from '@/lib/upload';
import type { UploadSlot } from '@/lib/types';

export async function transfer(files: File[], duration: number, once: boolean) {
  const res = await api<{ uploads: UploadSlot[]; chunk_size: number; transfer: string }>('POST', '/api/uploads', {
    duration, once, files: files.map(({ name, size }) => ({ name, size })),
  });
  for (const [i, slot] of res.uploads.entries()) {
    await uploadToSlot(slot, files[i], res.chunk_size, () => {}, () => false);
  }
  return res.transfer;
}

export function SendPage() {
  useTitle('Quick Send');
  const [duration, setDuration] = useState(86400);
  const [once, setOnce] = useState(false);
  const [busy, setBusy] = useState(false);
  const [link, setLink] = useState('');
  async function send(files: File[]) {
    if (busy || !files.length) return;
    setBusy(true);
    setLink('');
    try {
      const url = baseURL() + '/api/p/send/' + await transfer(files, duration, once);
      setLink(url);
      await copyText(url, 'Link');
    } catch (e) { fail(e); } finally { setBusy(false); }
  }
  useEffect(() => {
    const over = (e: DragEvent) => e.preventDefault();
    function drop(e: DragEvent) {
      e.preventDefault();
      if (e.dataTransfer) void send(Array.from(e.dataTransfer.files));
    }
    window.addEventListener('dragover', over);
    window.addEventListener('drop', drop);
    return () => {
      window.removeEventListener('dragover', over);
      window.removeEventListener('drop', drop);
    };
  });
  return <>
    <div className={pageHead}><h1>Quick Send</h1></div>
    <div className={card + ' grid gap-5 p-6'}>
      <label>Delete temporary files after <select disabled={busy} value={duration} onChange={e => setDuration(+e.target.value)}>
        <option value="3600">1 hour</option><option value="86400">24 hours</option>
      </select></label>
      <label><input type="checkbox" checked={once} disabled={busy} onChange={e => setOnce(e.target.checked)} /> One download only</label>
      <label className="cursor-pointer rounded-lg border border-dashed p-12 text-center">
        {busy ? 'Uploading…' : 'Drop files anywhere or click to choose. The link will be copied automatically.'}
        <input className="sr-only" type="file" multiple disabled={busy} onChange={e => {
          void send(Array.from(e.target.files || []));
          e.target.value = '';
        }} />
      </label>
      {link && <div className="flex gap-2"><input className="min-w-0 flex-1" readOnly value={link} onFocus={e => e.target.select()} /><Button onClick={() => copyText(link)}>Copy link</Button></div>}
    </div>
  </>;
}
