import { createStore, del, get, keys as storedKeys, set } from 'idb-keyval';
import { useAppState } from '@/lib/store';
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
  owner: string;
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
      owner: getState().user!.id, id: nextId++, file, path, name: path || file.name, folderId, loaded: 0, status: 'queued', cancelled: false,
    }));
    snap.items.push(...items);
    emit();
    const limit = getState().parallelUploads;
    const resume = localStorage.getItem('resume:' + items[0].owner) === 'yes';
    // Give the first workers slots while the server prepares the rest.
    const first = items.length > 2 * limit ? limit : items.length;
    const batches: Promise<void>[] = [];
    async function prepare(batch: Item[]) {
      try {
        const res = await api<{ uploads: UploadSlot[]; chunk_size: number }>('POST', '/api/uploads', {
          folder_id: folderId || '',
          files: batch.map((it) => ({ name: it.file.name, size: it.file.size, path: it.path })),
        });
        batch.forEach((it, j) => { it.slot = res.uploads[j]; it.chunk = res.chunk_size; });
        for (const it of batch) {
          if (it.cancelled) uploads.cancel(it);
          else if (resume) {
            // IndexedDB orders these writes before subsequent completion deletes.
            void persist(it).catch(() => {
              fail(new Error('Browser storage unavailable. Keep this tab open to finish uploading.'));
            });
          }
        }
      } catch (e) {
        for (const it of batch) {
          if (!it.cancelled) { it.status = 'error'; it.error = errorMessage(e); }
        }
        emit();
        fail(e);
      }
    }
    batches.push(prepare(items.slice(0, first)));
    for (let i = first; i < items.length; i += 500) {
      const batch = items.slice(i, i + 500);
      batches.push(batches[batches.length - 1].then(() => prepare(batch)));
    }
    await pool(items, limit, async (it, index) => {
      await batches[index < first ? 0 : 1 + Math.floor((index - first) / 500)];
      if (it.slot && !it.cancelled) await runOnce(it);
    });
  },

  async run(it: Item) {
    if (it.cancelled || !it.slot) return;
    update(it, { status: 'uploading' });
    try {
      await uploadToSlot(it.slot, it.file, it.chunk || getState().chunkSize, (n) => { it.loaded = n; emitSoon(); }, () => it.cancelled);
      forget(it);
      update(it, { status: 'done', loaded: it.file.size });
      fileLanded(it.folderId);
    } catch (e) {
      if (it.cancelled) return;
      update(it, { status: 'error', error: errorMessage(e) });
    }
  },

  cancel(it: Item) {
    forget(it); it.cancelled = true;
    if (it.slot && it.status !== 'done') {
      api('DELETE', `/api/uploads/${it.slot.id}`, undefined, { 'X-Upload-Token': it.slot.token }).catch(() => {});
    }
    update(it, { status: 'cancelled' });
  },

  clear() { snap.items.forEach(forget); snap.items = []; emit(); },
  toggle() { snap.collapsed = !snap.collapsed; emit(); },
};

window.addEventListener('beforeunload', (e) => {
  if (snap.items.some(active) || publicUpload.busy) { e.preventDefault(); e.returnValue = ''; }
});

let store: ReturnType<typeof createStore>;
function queue(){return store ||= createStore('tossr-queue','uploads');}
function queueKey(it:Item){return it.owner+':'+it.slot?.id;}
async function persist(it: Item) { await set(queueKey(it), it, queue()); }
function forget(it:Item){if(it.slot && window.indexedDB) void del(queueKey(it),queue()).catch(()=>{});}
async function runOnce(it:Item){
  if (navigator.locks) await navigator.locks.request(queueKey(it), {ifAvailable:true}, async lock=>{
    if(lock) await uploads.run(it);
    else update(it,{status:'error',error:'Uploading in another tab'});
  });
  else await uploads.run(it);
}
async function recover(owner:string){
  const pending: Item[]=[];
  for(const key of await storedKeys(queue())){
    if(!String(key).startsWith(owner+':'))continue;
    const it=await get<Item>(key,queue());
    if(!it?.slot||it.owner!==owner||getState().user?.id!==owner||snap.items.some(x=>x.slot?.id===it.slot?.id))continue;
    it.id=nextId++;snap.items.push(it);pending.push(it);
  }
  emit();
  await pool(pending,getState().parallelUploads,runOnce);
}
export function UploadPanel() {
  const { user } = useAppState();
  const owner=user && !user.mfa && !user.must_change_password ? user.id : '';
  useEffect(()=>{
    if(owner && localStorage.getItem('resume:'+owner)==='yes') void recover(owner).catch(fail);
  },[owner]);
  const { items: all, collapsed } = useSyncExternalStore((l) => { listeners.add(l); return () => { listeners.delete(l); }; }, () => snap);
  const ref = useRef<HTMLDivElement>(null);
  const items=all.filter(it=>it.owner===owner);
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
                {it.status==='error' && it.slot && <Button size="sm" onClick={()=>runOnce(it)}>Retry</Button>}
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
