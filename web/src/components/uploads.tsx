import { ChevronDown, X } from 'lucide-react';
import { useEffect, useRef, useSyncExternalStore } from 'react';
import { api, errorMessage } from '@/lib/api';
import { keys, refresh, refreshUsage } from '@/lib/query';
import { getState, publicUpload } from '@/lib/store';
import type { UploadSlot } from '@/lib/types';
import { pool, uploadToSlot, type PickedFile } from '@/lib/upload';
import { cn } from '@/lib/utils';
import { fail, Progress } from './common';
import { Button } from './ui/button';

// Uploads by the signed-in user, shown in a floating panel. Lives outside React
// so uploads keep running while the user moves between pages.

type Status = 'queued' | 'uploading' | 'done' | 'error' | 'cancelled';

interface Item {
  id: number;
  file: File;
  path: string;
  name: string;
  folderId: string;
  loaded: number;
  status: Status;
  cancelled: boolean;
  error?: string;
  slot?: UploadSlot;
  chunk?: number;
}

interface Snapshot { items: Item[]; collapsed: boolean }

let snap: Snapshot = { items: [], collapsed: false };
let nextId = 1;
const listeners = new Set<() => void>();
const emit = () => { snap = { ...snap, items: [...snap.items] }; listeners.forEach((l) => l()); };
const update = (it: Item, patch: Partial<Item>) => { Object.assign(it, patch); emit(); };

// progress events are frequent: repaint at most once per frame
let frame = 0;
const emitSoon = () => { if (!frame) frame = requestAnimationFrame(() => { frame = 0; emit(); }); };

// refresh the folder listing shortly after files land
let reloadTimer: ReturnType<typeof setTimeout> | undefined;
function fileLanded(folderId: string) {
  clearTimeout(reloadTimer);
  reloadTimer = setTimeout(() => { refresh(keys.folder(folderId), ['search']); void refreshUsage(); }, 400);
}

const active = (i: Item) => i.status === 'uploading' || i.status === 'queued';

export const uploads = {
  async add(entries: PickedFile[], folderId: string) {
    if (!entries.length) return;
    const items: Item[] = entries.map(({ file, path }) => ({
      id: nextId++, file, path, name: path || file.name, folderId, loaded: 0, status: 'queued', cancelled: false,
    }));
    snap.items.push(...items);
    emit();
    // start in batches so huge folder drops don't hit request limits
    for (let i = 0; i < items.length; i += 500) {
      const batch = items.slice(i, i + 500);
      try {
        const res = await api<{ uploads: UploadSlot[]; chunk_size: number }>('POST', '/api/uploads', {
          folder_id: folderId || '',
          files: batch.map((it) => ({ name: it.file.name, size: it.file.size, path: it.path })),
        });
        batch.forEach((it, j) => { it.slot = res.uploads[j]; it.chunk = res.chunk_size; });
      } catch (e) {
        batch.forEach((it) => { it.status = 'error'; it.error = errorMessage(e); });
        fail(e);
      }
    }
    emit();
    await pool(items.filter((it) => it.slot), getState().parallelUploads, (it) => this.run(it));
  },

  async run(it: Item) {
    if (it.cancelled || !it.slot) return;
    update(it, { status: 'uploading' });
    try {
      await uploadToSlot(it.slot, it.file, it.chunk || getState().chunkSize, (n) => { it.loaded = n; emitSoon(); }, () => it.cancelled);
      update(it, { status: 'done', loaded: it.file.size });
      fileLanded(it.folderId);
    } catch (e) {
      if (it.cancelled) return;
      update(it, { status: 'error', error: errorMessage(e) });
    }
  },

  cancel(it: Item) {
    it.cancelled = true;
    if (it.slot && it.status !== 'done') {
      api('DELETE', `/api/uploads/${it.slot.id}`, undefined, { 'X-Upload-Token': it.slot.token }).catch(() => {});
    }
    update(it, { status: 'cancelled' });
  },

  clear() { snap.items = []; emit(); },
  toggle() { snap.collapsed = !snap.collapsed; emit(); },
};

window.addEventListener('beforeunload', (e) => {
  if (snap.items.some(active) || publicUpload.busy) { e.preventDefault(); e.returnValue = ''; }
});

export function UploadPanel() {
  const { items, collapsed } = useSyncExternalStore((l) => { listeners.add(l); return () => { listeners.delete(l); }; }, () => snap);
  const ref = useRef<HTMLDivElement>(null);
  const shown = items.length > 0;
  // toasts sit in the same corner: lift them above the panel
  useEffect(() => {
    const el = ref.current;
    const root = document.documentElement.style;
    if (!el) { root.removeProperty('--upanel-h'); return; }
    const ro = new ResizeObserver(() => root.setProperty('--upanel-h', `${el.offsetHeight + 8}px`));
    ro.observe(el);
    return () => { ro.disconnect(); root.removeProperty('--upanel-h'); };
  }, [shown]);
  if (!shown) return null;
  const running = items.filter(active).length;
  const done = items.filter((i) => i.status === 'done').length;
  return (
    <div
      ref={ref}
      className="fixed right-4 bottom-4 z-60 w-[min(360px,calc(100vw-32px))] overflow-hidden rounded-md border border-border-strong bg-surface shadow-[0_6px_24px_rgba(0,0,0,.16)]"
    >
      <div className={cn('flex items-center gap-1 py-1.5 pr-1.5 pl-3 text-md font-medium', !collapsed && 'border-b')}>
        <span className="min-w-0 flex-1">{running ? `Uploading ${running} file${running > 1 ? 's' : ''}…` : `${done} upload${done !== 1 ? 's' : ''} complete`}</span>
        <Button variant="ghost" size="icon-sm" title="Collapse" onClick={() => uploads.toggle()}><ChevronDown /></Button>
        {running ? null : <Button variant="ghost" size="icon-sm" title="Close" onClick={() => uploads.clear()}><X /></Button>}
      </div>
      <div className={cn('max-h-[300px] overflow-auto', collapsed && 'hidden')}>
        {items.map((it) => {
          const pct = it.file.size ? Math.round((it.loaded / it.file.size) * 100) : it.status === 'done' ? 100 : 0;
          const st = { queued: 'Waiting', uploading: `${pct}%`, done: 'Done', error: it.error || 'Failed', cancelled: 'Cancelled' }[it.status];
          const fill = it.status === 'done' ? 'bg-ok' : it.status === 'error' ? 'bg-danger' : 'bg-brand';
          return (
            <div key={it.id} className="border-b px-3 py-[7px] last:border-b-0">
              <div className="flex items-center gap-2 text-md">
                <span className="min-w-0 flex-1 truncate" title={it.name}>{it.name}</span>
                <span className={cn('text-xs whitespace-nowrap', it.status === 'error' ? 'text-danger' : 'text-fg-3')}>{st}</span>
                {active(it) ? <Button variant="ghost" size="icon-sm" title="Cancel" onClick={() => uploads.cancel(it)}><X /></Button> : null}
              </div>
              <Progress pct={it.status === 'done' ? 100 : pct} className="mt-[5px] h-0.5" fill={fill} />
            </div>
          );
        })}
      </div>
    </div>
  );
}
