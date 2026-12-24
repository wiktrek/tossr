import { tr } from '@/lib/language';
import {library,star} from './library';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import {
  CheckSquare, Download, Eye, Folder as FolderI, FolderInput, FolderOpen, FolderPlus, FolderSearch, FolderUp, LayoutGrid, Link as LinkIcon, List, MapPinOff,
  Pencil, RefreshCw, Tags, Trash2, Upload, X,
} from 'lucide-react';
import { memo, useEffect, useMemo, useState, type DragEvent as ReactDragEvent, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react';
import { Empty, FileThumb, fail, FolderIcon, SearchInput, Segmented, Tag, toast, useTitle } from '@/components/common';
import { Button, buttonVariants, REVEAL } from '@/components/ui/button';
import { ContextMenuHost, MenuButton, openContextMenu, type MenuItem } from '@/components/menu';
import { confirmDialog, inputDialog } from '@/components/dialogs';
import { pickFolder } from '@/components/folder-picker';
import { previewDialog } from '@/components/preview';
import { shareDialog } from '@/components/share-dialog';
import {
  cycleTag, deleteSmartFolder, emptyRule, renameSmartFolder, RuleSummary, ruleHasTags, ruleIsEmpty, smartFolderDialog, TagDots, TagFilter, TagList,
  tagItemsDialog, tagMenu, tagSubmenu, useTagMap, type TagMap,
} from '@/components/tags';
import { uploads } from '@/components/uploads';
import { api } from '@/lib/api';
import { fmtDate, fmtSize, plural } from '@/lib/format';
import { queries, refresh, refreshUsage } from '@/lib/query';
import { Link, navigate, prefetch } from '@/lib/router';
import { can } from '@/lib/store';
import type { FileItem, Folder, SmartFolder, TagInfo, TagRule } from '@/lib/types';
import { filesFromDrop, pickFiles } from '@/lib/upload';
import { actionsCell, card, hideSm, numCell, pageHead, pageLoading, table } from '@/lib/styles';
import { cn } from '@/lib/utils';

type Kind = 'folders' | 'files';

const changed = () => refresh(['folder'], ['search'], ['tree'], ['smart']);

async function newFolder(parentId: string, initial = ''): Promise<Folder | null> {
  const name = await inputDialog('New folder', 'Name', initial, { action: 'Create', placeholder: 'e.g. Invoices 2026' });
  if (!name) return null;
  try { const f = await api<Folder>('POST', '/api/folders', { parent_id: parentId || '', name }); changed(); return f; } catch (e) { fail(e); return null; }
}

// Keep folder-first order for nested moves and duplicate names.
async function moveItems(folders: Folder[], files: FileItem[], dest: string) {
  const folderIds = folders.filter((f) => f.id !== dest).map((f) => f.id);
  const fileIds = files.map((f) => f.id);
  let moved = 0;
  for (let i = 0; i < folderIds.length + fileIds.length; i += 100) {
    const batch = folderIds.slice(i, i + 100);
    const start = Math.max(0, i - folderIds.length);
    try {
      const result = await api<{ moved: number; errors: string[] }>('POST', '/api/move', {
        folder_id: dest, folders: batch, files: fileIds.slice(start, start + 100 - batch.length),
      });
      moved += result.moved;
      result.errors.forEach(fail);
    } catch (e) {
      fail(e);
      // A lost response can hide committed moves. Refresh without replaying them.
      changed();
      return moved;
    }
  }
  if (moved) changed();
  return moved;
}

// make a folder and put the items in it; `parentId` undefined asks where
async function moveIntoNewFolder(folders: Folder[], files: FileItem[], parentId?: string, name = '') {
  const n = folders.length + files.length;
  if (!n) return false;
  let parent = parentId;
  if (parent === undefined) {
    const picked = await pickFolder('Where should the new folder go?', { action: 'Choose' });
    if (picked === null) return false;
    parent = picked;
  }
  const dest = await newFolder(parent, name);
  if (!dest) return false;
  const moved = await moveItems(folders, files, dest.id);
  if (moved) toast(`Moved ${plural(moved, 'item')} into “${dest.name}”`, { action: { label: 'Open', onClick: () => goFolder(dest) } });
  return moved > 0;
}

// a real folder holding everything a filter or smart folder lists right now
async function gatherIntoFolder(folders: Folder[], files: FileItem[], name: string, parentId?: string) {
  const n = folders.length + files.length;
  if (!n) { toast('Nothing to move'); return; }
  const ok = await confirmDialog(
    `Move ${plural(n, 'item')} into a new folder?`,
    'They leave the folders they’re in now and go together into one new folder. Their tags stay.',
    { danger: false, label: 'Continue' },
  );
  if (ok) await moveIntoNewFolder(folders, files, parentId, name);
}

async function renameItem(kind: Kind, item: Folder | FileItem) {
  const name = await inputDialog('Rename', 'New name', item.name, { placeholder: item.name });
  if (!name || name === item.name) return;
  try { await api('PATCH', `/api/${kind}/${item.id}`, { name }); changed(); } catch (e) { fail(e); }
}

async function deleteItem(kind: Kind, item: Folder | FileItem) {
  const what = kind === 'folders' ? 'this folder and everything inside it' : 'this file';
  if (!(await confirmDialog(`Delete “${item.name}”?`, `This moves ${what} to the recycle bin. Share links to it will stop working.`))) return;
  try {
    await api('DELETE', `/api/${kind}/${item.id}`);
    toast('Deleted'); changed(); refresh(['shares']); void refreshUsage();
  } catch (e) { fail(e); }
}

async function moveItem(kind: Kind, item: Folder | FileItem) {
  const current = kind === 'folders' ? (item as Folder).parent_id : (item as FileItem).folder_id || '';
  const dest = await pickFolder(`Move “${item.name}”`, { exclude: kind === 'folders' ? item.id : null, current });
  if (dest === null) return;
  try { await api('PATCH', `/api/${kind}/${item.id}`, { folder_id: dest }); toast('Moved'); changed(); } catch (e) { fail(e); }
}

const download = (url: string) => { location.href = url; };
const fileUrl = (f: FileItem) => `/api/files/${f.id}/download`;
const open = (f: FileItem) => previewDialog(f, fileUrl(f));

async function inheritance(kind: string,id: string) {
  try {
    const path='/api/me/privacy';
    const hidden=await api<boolean>('POST',path,{kind,id});
    if(!await confirmDialog(hidden?'Restore inherited sharing?':'Exclude from parent shares?', 'Direct links to this item stay unchanged.',{danger:false,label:hidden?'Restore':'Exclude'}))return;
    await api('POST',path,{kind,id,private:!hidden});
    refresh(['shares']);toast(hidden?'Inheritance restored':'Excluded from parent shares');
  }catch(e){fail(e);}
}

function folderMenu(f: Folder): MenuItem[] {
  return [
    can('organize') && { icon: FolderI, label: 'Pin or unpin folder', action: () => star(f.id,true) },
    can('share') && { icon: LinkIcon, label:'Inherited access…', action:()=>inheritance('folders',f.id) },
    { icon: FolderOpen, label: 'Open', action: () => goFolder(f) },
    can('organize') && { icon: FolderPlus, label: 'New folder inside…', action: () => newFolder(f.id) },
    '-',
    can('share') && { icon: LinkIcon, label: 'Share link', action: () => shareDialog({ folder: f }) },
    { icon: Download, label: 'Download as zip', action: () => download(`/api/folders/${f.id}/zip`) },
    '-',
    can('organize') && { icon: Pencil, label: 'Rename', action: () => renameItem('folders', f) },
    can('organize') && { icon: FolderInput, label: 'Move', action: () => moveItem('folders', f) },
    tagSubmenu({ folders: [f], files: [] }),
    '-',
    can('delete') && { icon: Trash2, label: 'Delete', danger: true, action: () => deleteItem('folders', f) },
  ];
}

function fileMenu(f: FileItem, isSearch: boolean): MenuItem[] {
  return [
    can('share') && { icon: LinkIcon, label:'Inherited access…', action:()=>inheritance('files',f.id) },
    { icon: Eye, label: 'Open', action: () => open(f) },
    can('organize') && { icon: Tags, label: 'Add or remove favorite', action: () => star(f.id) },
    { icon: Pencil, label: 'Description & comments', action: () => library(f) },
    f.name.toLowerCase().endsWith('.zip') && { icon: FolderOpen, label: 'Browse ZIP', action: () => library(f,true) },
    { icon: Download, label: 'Download', action: () => download(fileUrl(f)) },
    can('share') && { icon: LinkIcon, label: 'Share link', action: () => shareDialog({ file: f }) },
    '-',
    isSearch && f.folder_id ? { icon: FolderI, label: 'Show in folder', action: () => navigate(`/folder/${f.folder_id}`) } : null,
    can('organize') && { icon: Pencil, label: 'Rename', action: () => renameItem('files', f) },
    can('organize') && { icon: FolderInput, label: 'Move', action: () => moveItem('files', f) },
    tagSubmenu({ folders: [], files: [f] }),
    can('upload') && cleanable(f) && { icon: MapPinOff, label: 'Remove location and camera details', action: () => cleanItem(f) },
    '-',
    can('delete') && { icon: Trash2, label: 'Delete', danger: true, action: () => deleteItem('files', f) },
  ];
}

// list or grid, remembered per browser
type View = 'list' | 'grid';
const VIEWS = [['list', List, 'List'], ['grid', LayoutGrid, 'Grid']] as const;
function readView(): View {
  try { return localStorage.getItem('tossr-view') === 'grid' ? 'grid' : 'list'; } catch { return 'list'; }
}
function saveView(v: View) {
  try { localStorage.setItem('tossr-view', v); } catch { /* private mode */ }
}

const stop = (e: MouseEvent) => e.stopPropagation();
// Shift-click picks a range: don't let it also select the text in between
const noShiftText = (e: MouseEvent) => { if (e.shiftKey) e.preventDefault(); };
// a breadcrumb link, highlighted while items are dragged over it
const crumb = (target: boolean) => cn(
  'rounded-sm px-1 py-px hover:no-underline',
  target ? 'bg-brand/18 text-fg shadow-[inset_0_0_0_2px_var(--accent)]' : 'text-fg-3 hover:bg-surface-2 hover:text-fg',
);
const goFolder = (f: Folder) => navigate(`/folder/${f.id}`);
const hoverFolder = (f: Folder) => prefetch(`/folder/${f.id}`);

// ---- selection: tick boxes, Ctrl/⌘-click and Shift-click pick items without opening them

// keys are 'd:<id>' for folders and 'f:<id>' for files
type Sel = Set<string>;
const dkey = (f: Folder) => `d:${f.id}`;
const fkey = (f: FileItem) => `f:${f.id}`;

interface Selection {
  sel: Sel;
  active: boolean; // something is selected: plain clicks select too
  toggle: (key: string, e?: MouseEvent | null) => void;
  all: (on: boolean) => void;
}

function useSelection(order: string[]): Selection & { clear: () => void } {
  const [sel, setSel] = useState<Sel>(() => new Set());
  const [anchor, setAnchor] = useState<string | null>(null);
  // drop items that are no longer listed (deleted, moved, new search)
  useEffect(() => {
    setSel((cur) => {
      if (!cur.size) return cur;
      const keep = new Set(order);
      const next = new Set([...cur].filter((k) => keep.has(k)));
      return next.size === cur.size ? cur : next;
    });
  }, [order]);
  const clear = () => { setSel(new Set()); setAnchor(null); };
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => { if (e.key === 'Escape' && !document.querySelector('[role=dialog]')) clear(); };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);
  const toggle = (key: string, e?: MouseEvent | null) => {
    setSel((cur) => {
      const next = new Set(cur);
      if (e?.shiftKey && anchor && order.includes(anchor)) {
        const [a, b] = [order.indexOf(anchor), order.indexOf(key)].sort((x, y) => x - y);
        for (const k of order.slice(a, b + 1)) next.add(k);
      } else if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
    if (!e?.shiftKey) setAnchor(key);
  };
  const all = (on: boolean) => setSel(on ? new Set(order) : new Set());
  return { sel, active: sel.size > 0, toggle, all, clear };
}

// a click on a row or tile: select when selecting (or with a modifier), otherwise open
const clickWith = (s: Selection, key: string, openIt: () => void) => (e: MouseEvent) => {
  if (s.active || e.ctrlKey || e.metaKey || e.shiftKey) { e.preventDefault(); s.toggle(key, e); } else openIt();
};

// in tables the box shows on row hover, while selecting, or when ticked; tiles place it themselves
const TABLE_BOX = 'opacity-0 checked:opacity-100 focus-visible:opacity-100 [tr:hover_&]:opacity-100 group-data-selecting/list:opacity-100 [@media(hover:none)]:opacity-100';

function SelectBox({ s, k, label, className = TABLE_BOX }: { s: Selection; k: string; label: string; className?: string }) {
  return (
    <input
      type="checkbox" className={cn('grid!', className)} aria-label={`Select ${label}`} checked={s.sel.has(k)}
      onClick={(e) => { e.stopPropagation(); s.toggle(k, e); }} onChange={() => {}}
    />
  );
}

const CLEANABLE = new Set(['image/jpeg', 'image/png', 'image/webp']);
const cleanable = (f: FileItem) => CLEANABLE.has(f.mime);

async function cleanFiles(files: FileItem[]) {
  let done = 0, saved = 0;
  for (const f of files) {
    try {
      const r = await api<FileItem>('POST', `/api/files/${f.id}/clean`);
      done++; saved += f.size - r.size;
    } catch (e) { fail(e); }
  }
  if (done) {
    toast(files.length === 1 ? 'Location and camera details removed' : `Cleaned ${done} of ${files.length} photos`);
    changed();
    if (saved) void refreshUsage();
  }
}

async function cleanItem(f: FileItem) {
  const ok = await confirmDialog(
    `Clean “${f.name}”?`,
    'This removes location, camera and other details stored inside the photo. The picture itself is unchanged. This can’t be undone.',
    { danger: false, label: 'Remove details' },
  );
  if (ok) await cleanFiles([f]);
}

// ---- drag items onto a folder (or a breadcrumb) to move them

// marks our own drags, so the page-wide upload drop zone ignores them
const ITEMS_TYPE = 'application/x-tossr-items';
interface Dragged { folders: Folder[]; files: FileItem[] }
// dataTransfer can't be read during dragover, so the dragged items live here
let dragged: Dragged | null = null;

type DragProps = {
  draggable?: boolean;
  onDragStart?: (e: ReactDragEvent) => void;
  onDragEnd?: () => void;
  onDragOver?: (e: ReactDragEvent) => void;
  onDragLeave?: (e: ReactDragEvent) => void;
  onDrop?: (e: ReactDragEvent) => void;
};

interface DragMove {
  source: (key: string) => DragProps;
  target: (folderId: string, name: string) => DragProps;
  over: string | null; // folder id under the pointer ('' = top level)
}

// a small label next to the pointer: "Report.pdf" or "3 items"
function dragLabel(e: ReactDragEvent, d: Dragged) {
  const n = d.folders.length + d.files.length;
  const el = document.createElement('div');
  el.className = 'pointer-events-none fixed -top-[1000px] left-0 max-w-[260px] truncate rounded-md border border-border-strong bg-surface px-2.5 py-1.5 text-md font-medium text-fg';
  el.textContent = n === 1 ? (d.folders[0] || d.files[0]).name : `${n} items`;
  document.body.append(el);
  e.dataTransfer.setDragImage(el, -12, -12);
  setTimeout(() => el.remove());
}

function useDragMove(s: Selection & { clear: () => void }, folders: Folder[], files: FileItem[]): DragMove {
  const [over, setOver] = useState<string | null>(null);
  if (!can('organize')) return { source: () => ({}), target: () => ({}), over: null };

  // a folder can't go into itself (deeper levels are refused by the server)
  const accepts = (dest: string) => !!dragged && !dragged.folders.some((f) => f.id === dest);

  async function moveTo(d: Dragged, dest: string, name: string) {
    const folders = d.folders.filter((f) => f.id !== dest && f.parent_id !== dest);
    const files = d.files.filter((f) => (f.folder_id || '') !== dest);
    if (!folders.length && !files.length) return;
    const moved = await moveItems(folders, files, dest);
    if (moved) {
      const label = folders.length + files.length === 1 ? `“${(folders[0] || files[0]).name}”` : plural(moved, 'item');
      toast(`Moved ${label} to “${name}”`);
      s.clear();
    }
  }

  return {
    over,
    source: (key) => ({
      draggable: true,
      onDragStart: (e) => {
        // dragging a ticked item takes the whole selection along
        const keys = s.sel.has(key) ? s.sel : new Set([key]);
        dragged = { folders: folders.filter((f) => keys.has(dkey(f))), files: files.filter((f) => keys.has(fkey(f))) };
        e.dataTransfer.effectAllowed = 'move';
        e.dataTransfer.setData(ITEMS_TYPE, '1');
        dragLabel(e, dragged);
      },
      onDragEnd: () => { dragged = null; setOver(null); },
    }),
    target: (dest, name) => ({
      onDragOver: (e) => {
        if (!e.dataTransfer.types.includes(ITEMS_TYPE) || !accepts(dest)) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        if (over !== dest) setOver(dest);
      },
      onDragLeave: (e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver((cur) => (cur === dest ? null : cur));
      },
      onDrop: (e) => {
        const d = dragged;
        dragged = null; setOver(null);
        if (!d || !e.dataTransfer.types.includes(ITEMS_TYPE)) return;
        e.preventDefault(); e.stopPropagation();
        void moveTo(d, dest, name);
      },
    }),
  };
}

// Selection and drag state change often, but the per-item dropdown does not.
const ItemMenu = memo(function ItemMenu(props: { folder: Folder } | { file: FileItem; isSearch: boolean }) {
  const items = () => 'folder' in props ? folderMenu(props.folder) : fileMenu(props.file, props.isSearch);
  return <MenuButton items={items} className={REVEAL} />;
});

type TileState = 'normal' | 'selected' | 'drop-target';

function Tile({ state, onClick, onHover, onMenu, preview, name, meta, tags, actions, select, drag }: {
  state: TileState; onClick: (e: MouseEvent) => void; onHover?: () => void; onMenu: (e: MouseEvent) => void; preview: ReactNode; name: string; meta: string;
  tags?: ReactNode; actions: ReactNode; select: ReactNode; drag?: DragProps;
}) {
  return (
    <div
      {...drag}
      className={cn(
        'group/tile relative flex min-w-0 cursor-pointer flex-col overflow-hidden rounded-md border bg-surface focus-visible:outline-2 focus-visible:outline-focus',
        state === 'normal' && 'border-border hover:border-border-strong',
        state === 'selected' && 'border-brand shadow-[0_0_0_1px_var(--accent)]',
        state === 'drop-target' && 'border-brand shadow-[0_0_0_2px_var(--accent)]',
      )}
      tabIndex={0} onClick={onClick} onMouseDown={noShiftText} onMouseEnter={onHover} onContextMenu={onMenu}
      onKeyDown={(e: KeyboardEvent) => { if (e.key === 'Enter') onClick(e as unknown as MouseEvent); }}
    >
      <div className={cn(
        'grid aspect-4/3 [content-visibility:auto] place-items-center overflow-hidden text-fg-3 [&_img]:size-full [&_img]:rounded-none [&_svg]:size-8 [&_svg]:stroke-[1.4]',
        state === 'normal' && 'bg-surface-2',
        state === 'selected' && 'bg-[color-mix(in_srgb,var(--accent)_12%,var(--surface-2))]',
        state === 'drop-target' && 'bg-[color-mix(in_srgb,var(--accent)_18%,var(--surface-2))]',
      )}>
        {preview}
      </div>
      <div
        className={cn(
          'absolute top-2 left-2 leading-none transition-opacity duration-[120ms]',
          state === 'selected' ? 'opacity-100' : 'opacity-0 group-focus-within/tile:opacity-100 group-hover/tile:opacity-100 group-data-selecting/list:opacity-100 [@media(hover:none)]:opacity-100',
        )}
        onClick={stop}
      >
        {select}
      </div>
      <div className="flex items-center gap-1 py-1.5 pr-1 pl-2.5 text-md">
        <div className="min-w-0 flex-1"><div className="truncate" title={name}>{name}</div><div className="flex items-center gap-1.5 text-sm text-fg-3">{meta}{tags}</div></div>
        <div onClick={stop}>{actions}</div>
      </div>
    </div>
  );
}

const TILE_BOX = 'shadow-[0_1px_3px_rgba(0,0,0,.18)]';

// a right-click on an item: the selection's menu when the item is ticked along with others, else its own
type MenuFor = (key: string, items: () => MenuItem[]) => (e: MouseEvent) => void;

const iconBtn = buttonVariants({ variant: 'ghost', size: 'icon-sm', className: REVEAL });

// These cells are independent of selection and drag state.
const FileDetails = memo(function FileDetails({ file: f, isSearch, canShare }: {
  file: FileItem; isSearch: boolean; canShare: boolean;
}) {
  return <>
    <td className={cn(numCell, hideSm)}>{fmtSize(f.size)}</td>
    <td className={cn(numCell, hideSm)}>{fmtDate(f.created_at, false)}</td>
    <td className={actionsCell}>
      <div className="flex items-center justify-end gap-0.5">
        <a className={iconBtn} title="Download" href={fileUrl(f)} onClick={stop}><Download /></a>
        {canShare ? <button className={iconBtn} title="Share" onClick={(e) => { stop(e); shareDialog({ file: f }); }}><LinkIcon /></button> : null}
        <ItemMenu file={f} isSearch={isSearch} />
      </div>
    </td>
  </>;
});

function Listing({ folders, files, isSearch, tagged, view, s, dnd, tags, onTag, menu, empty }: {
  folders: Folder[]; files: FileItem[]; isSearch: boolean; tagged: boolean; view: View; s: Selection; dnd: DragMove;
  tags: TagMap; onTag?: (id: string) => void; menu: MenuFor; empty?: ReactNode;
}) {
  const dropOn = (f: Folder) => ({ ...dnd.source(dkey(f)), ...dnd.target(f.id, f.name) });
  const onTagMenu = (t: TagInfo, e: MouseEvent) => openContextMenu(e, () => tagMenu(t, onTag));
  if (!folders.length && !files.length) {
    return (
      <div className={card}>
        {empty || (
          <Empty title={tagged && isSearch ? 'Nothing found with these tags' : isSearch ? 'No matches' : 'Empty folder'}>
            <p>{tagged ? 'Tag items from their menu.'
              : isSearch ? null : can('upload') ? 'Drop files here to upload.' : null}</p>
          </Empty>
        )}
      </div>
    );
  }
  const total = folders.length + files.length;
  // while anything is ticked, every row shows its tick box
  const selecting = s.active ? '' : undefined;
  const tileState = (key: string, folderId?: string): TileState =>
    folderId !== undefined && dnd.over === folderId ? 'drop-target' : s.sel.has(key) ? 'selected' : 'normal';
  const rowState = (key: string, folderId?: string) =>
    folderId !== undefined && dnd.over === folderId ? 'bg-brand/18 shadow-[inset_0_0_0_2px_var(--accent)]'
      : s.sel.has(key) ? 'bg-brand/12' : 'hover:bg-surface-2';
  const canShare = can('share');

  if (view === 'grid') {
    return (
      <div className="group/list grid grid-cols-[repeat(auto-fill,minmax(150px,1fr))] gap-2.5" data-selecting={selecting}>
        {folders.map((f) => (
          <Tile key={f.id} state={tileState(dkey(f), f.id)} onClick={clickWith(s, dkey(f), () => goFolder(f))} drag={dropOn(f)} onMenu={menu(dkey(f), () => folderMenu(f))}
            onHover={() => hoverFolder(f)} preview={<FolderIcon />} name={f.name} meta={fmtDate(f.created_at, false)} tags={<TagDots ids={f.tags} byId={tags} />}
            actions={<ItemMenu folder={f} />} select={<SelectBox s={s} k={dkey(f)} label={f.name} className={TILE_BOX} />} />
        ))}
        {files.map((f) => (
          <Tile key={f.id} state={tileState(fkey(f))} onClick={clickWith(s, fkey(f), () => open(f))} drag={dnd.source(fkey(f))} onMenu={menu(fkey(f), () => fileMenu(f, isSearch))}
            preview={<FileThumb file={f} />} name={f.name} meta={fmtSize(f.size)} tags={<TagDots ids={f.tags} byId={tags} />}
            actions={<ItemMenu file={f} isSearch={isSearch} />} select={<SelectBox s={s} k={fkey(f)} label={f.name} className={TILE_BOX} />} />
        ))}
      </div>
    );
  }

  const selCell = 'w-[1%] pr-0!';
  const nameCell = 'flex min-w-0 items-center gap-2.5';
  return (
    <div className={cn(card, 'group/list')} data-selecting={selecting}>
      <table className={table}>
        <thead>
          <tr>
            <th className={selCell}>
              <SelectAll checked={s.sel.size === total} indeterminate={s.active && s.sel.size < total} onChange={s.all} />
            </th>
            <th>{tr('Name')}</th><th className={cn(numCell, hideSm)}>{tr('Size')}</th><th className={cn(numCell, hideSm)}>{tr('Added')}</th><th />
          </tr>
        </thead>
        <tbody>
          {folders.map((f) => (
            <tr key={f.id} {...dropOn(f)} className={cn('cursor-pointer', rowState(dkey(f), f.id))} onClick={clickWith(s, dkey(f), () => goFolder(f))} onMouseDown={noShiftText} onMouseEnter={() => hoverFolder(f)}
              onContextMenu={menu(dkey(f), () => folderMenu(f))}>
              <td className={selCell}><SelectBox s={s} k={dkey(f)} label={f.name} /></td>
              <td><div className={nameCell}><FolderIcon /><span className="truncate">{f.name}</span><TagList ids={f.tags} byId={tags} onPick={onTag} onMenu={onTagMenu} /></div></td>
              <td className={cn(numCell, hideSm)}>—</td>
              <td className={cn(numCell, hideSm)}>{fmtDate(f.created_at, false)}</td>
              <td className={actionsCell}>
                <div className="flex items-center justify-end gap-0.5">
                  {can('share') ? <button className={iconBtn} title="Share" onClick={(e) => { stop(e); shareDialog({ folder: f }); }}><LinkIcon /></button> : null}
                  <ItemMenu folder={f} />
                </div>
              </td>
            </tr>
          ))}
          {files.map((f) => (
            <tr key={f.id} {...dnd.source(fkey(f))} className={cn('cursor-pointer', rowState(fkey(f)))} onClick={clickWith(s, fkey(f), () => open(f))} onMouseDown={noShiftText}
              onContextMenu={menu(fkey(f), () => fileMenu(f, isSearch))}>
              <td className={selCell}><SelectBox s={s} k={fkey(f)} label={f.name} /></td>
              <td>
                <div className={nameCell}>
                  <FileThumb file={f} />
                  <span className="truncate" title={f.name}>{f.name}</span>
                  {f.drop_id ? <Tag title="Received through a drop">drop</Tag> : null}
                  <TagList ids={f.tags} byId={tags} onPick={onTag} onMenu={onTagMenu} />
                </div>
              </td>
              <FileDetails file={f} isSearch={isSearch} canShare={canShare} />
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function SelectAll({ checked, indeterminate, onChange }: { checked: boolean; indeterminate: boolean; onChange: (on: boolean) => void }) {
  return (
    <input
      type="checkbox" className={cn('grid!', TABLE_BOX)} aria-label="Select all" checked={checked}
      ref={(el) => { if (el) el.indeterminate = indeterminate; }}
      onChange={(e) => onChange(e.target.checked)}
    />
  );
}

// ---- actions on everything ticked: the bar above the list, and the right-click menu of a ticked item

interface Picked { folders: Folder[]; files: FileItem[]; onDone: () => void; here: string }
const what = ({ folders, files }: Picked) => (folders.length + files.length === 1 ? `“${(folders[0] || files[0]).name}”` : `${folders.length + files.length} items`);

function downloadAll({ folders, files }: Picked) {
  if (!folders.length && files.length === 1) return download(fileUrl(files[0]));
  const p = new URLSearchParams();
  if (files.length) p.set('files', files.map((f) => f.id).join(','));
  if (folders.length) p.set('folders', folders.map((f) => f.id).join(','));
  download(`/api/zip?${p}`);
}

async function moveAll(x: Picked) {
  const dest = await pickFolder(`Move ${what(x)}`, { exclude: x.folders.length === 1 ? x.folders[0].id : null });
  if (dest === null) return;
  const moved = await moveItems(x.folders, x.files, dest);
  if (moved) { toast(`Moved ${plural(moved, 'item')}`); x.onDone(); }
}

async function deleteAll(x: Picked) {
  const { folders, files } = x;
  const parts = [files.length && plural(files.length, 'file'), folders.length && `${plural(folders.length, 'folder')} with everything inside`].filter(Boolean);
  if (!(await confirmDialog(`Delete ${what(x)}?`, `This moves ${parts.join(' and ')} to the recycle bin. Share links to them will stop working.`))) return;
  let gone = 0;
  for (const f of folders) { try { await api('DELETE', `/api/folders/${f.id}`); gone++; } catch (e) { fail(e); } }
  for (const f of files) { try { await api('DELETE', `/api/files/${f.id}`); gone++; } catch (e) { fail(e); } }
  if (gone) { toast(`Deleted ${plural(gone, 'item')}`); changed(); refresh(['shares']); void refreshUsage(); x.onDone(); }
}

async function cleanAll(x: Picked) {
  const photos = x.files.filter(cleanable);
  const ok = await confirmDialog(
    `Clean ${plural(photos.length, 'photo')}?`,
    'This removes location, camera and other details stored inside the photos. The pictures themselves are unchanged. This can’t be undone.',
    { danger: false, label: 'Remove details' },
  );
  if (ok) { await cleanFiles(photos); x.onDone(); }
}

async function bulkRename(x: Picked) {
  const pattern = await inputDialog('Bulk rename', 'Use {name}, {n} and {ext} (includes dot)', '{name}-{n}{ext}');
  if (!pattern) return;
  const items = [...x.folders.map(f=>({f,kind:'folders'})), ...x.files.map(f=>({f,kind:'files'}))];
  const plan = items.map(({f,kind},i)=>{
    const dot = kind==='files'?f.name.lastIndexOf('.'):-1;
    const ext = dot>0?f.name.slice(dot):'';
    const name = pattern.replace(/\{(name|n|ext)\}/g,(_,key)=>key==='n'?String(i+1):key==='ext'?ext:f.name.slice(0,f.name.length-ext.length));
    return {f,kind,name};
  });
  if (!await confirmDialog('Rename '+items.length+' items?',plan.slice(0,4).map(p=>p.name).join(', '),{danger:false,label:'Rename'})) return;
  let done=0;
  try {
    for(const {f,kind,name} of plan){await api('PATCH', '/api/'+kind+'/'+f.id,{name});done++}
  } catch(e){fail(e)} finally {toast('Renamed '+done+' of '+items.length);changed();x.onDone()}
}

function selectionMenu(x: Picked): MenuItem[] {
  const items = { folders: x.folders, files: x.files };
  return [
    can('organize') && {icon:Pencil,label:'Bulk rename',action:()=>bulkRename(x)},
    { icon: Download, label: 'Download as zip', action: () => downloadAll(x) },
    '-',
    can('organize') && { icon: FolderInput, label: 'Move…', action: () => moveAll(x) },
    can('organize') && { icon: FolderPlus, label: 'Move into new folder…', action: async () => { if (await moveIntoNewFolder(x.folders, x.files, x.here)) x.onDone(); } },
    tagSubmenu(items),
    can('upload') && x.files.some(cleanable) && { icon: MapPinOff, label: 'Remove location and camera details', action: () => cleanAll(x) },
    '-',
    can('delete') && { icon: Trash2, label: `Delete ${what(x)}`, danger: true, action: () => deleteAll(x) },
  ];
}

function SelectionBar(x: Picked) {
  const { folders, files, onDone } = x;
  const n = folders.length + files.length;
  const photos = files.filter(cleanable);
  return (
    <div
      className="sticky top-2 z-15 mb-3 flex items-center gap-1.5 rounded-md border border-border-strong bg-surface px-2 py-1.5 text-md font-medium shadow-[0_4px_16px_rgba(0,0,0,.08)] max-lg:top-14"
      role="toolbar" aria-label="Selected items"
    >
      <Button variant="ghost" size="icon-sm" title="Clear selection (Esc)" onClick={onDone}><X /></Button>
      <span className="min-w-0 flex-1">{`${n} selected`}</span>
      {can('organize') && <Button size="sm" title="Bulk rename" onClick={()=>bulkRename(x)}><Pencil /></Button>}
      <Button size="sm" onClick={() => downloadAll(x)}><Download /><span className={hideSm}>Download</span></Button>
      {can('organize') ? <Button size="sm" onClick={() => moveAll(x)}><FolderInput /><span className={hideSm}>Move</span></Button> : null}
      {can('organize') ? <Button size="sm" onClick={() => tagItemsDialog({ folders, files })}><Tags /><span className={hideSm}>Tag</span></Button> : null}
      {can('upload') && photos.length ? <Button size="sm" onClick={() => cleanAll(x)} title="Remove location and camera details"><MapPinOff /><span className={hideSm}>Clean photos</span></Button> : null}
      {can('delete') ? <Button variant="danger" size="sm" onClick={() => deleteAll(x)}><Trash2 /><span className={hideSm}>Delete</span></Button> : null}
    </div>
  );
}

// drag files anywhere on the page to upload them into the open folder
function useDropUpload(folderId: string) {
  const [over, setOver] = useState(false);
  useEffect(() => {
    if (!can('upload')) return;
    let depth = 0;
    // dragging a thumbnail inside the page can also announce 'Files': ignore our own drags
    const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files') && !e.dataTransfer.types.includes(ITEMS_TYPE);
    const enter = (e: DragEvent) => { if (hasFiles(e)) { depth++; setOver(true); } };
    const leave = () => { if (--depth <= 0) { depth = 0; setOver(false); } };
    const overFn = (e: DragEvent) => { if (hasFiles(e)) e.preventDefault(); };
    const drop = async (e: DragEvent) => {
      depth = 0; setOver(false);
      if (!e.dataTransfer || !hasFiles(e)) return;
      e.preventDefault();
      void uploads.add(await filesFromDrop(e.dataTransfer), folderId);
    };
    document.addEventListener('dragenter', enter);
    document.addEventListener('dragleave', leave);
    document.addEventListener('dragover', overFn);
    document.addEventListener('drop', drop);
    return () => {
      document.removeEventListener('dragenter', enter);
      document.removeEventListener('dragleave', leave);
      document.removeEventListener('dragover', overFn);
      document.removeEventListener('drop', drop);
    };
  }, [folderId]);
  return over;
}

// Keep keystrokes local so the whole listing only updates when the query changes.
function FileSearch({ onQuery }: { onQuery: (query: string) => void }) {
  const [search, setSearch] = useState('');
  const query = search.trim();
  useEffect(() => {
    const timer = setTimeout(() => onQuery(query), 220);
    return () => clearTimeout(timer);
  }, [query, onQuery]);
  return <SearchInput className="w-[220px] max-lg:order-5 max-lg:w-full" placeholder={tr('Search files')} value={search} onChange={setSearch} />;
}

// the selection, dragging, right-click menus and selection bar shared by folders and smart folders
function useItems(folders: Folder[], files: FileItem[], here: string) {
  const order = useMemo(() => [...folders.map(dkey), ...files.map(fkey)], [folders, files]);
  const selection = useSelection(order);
  const dnd = useDragMove(selection, folders, files);
  const picked: Picked = {
    folders: folders.filter((f) => selection.sel.has(dkey(f))),
    files: files.filter((f) => selection.sel.has(fkey(f))),
    onDone: selection.clear,
    here,
  };
  const menu: MenuFor = (key, items) => (e) => {
    openContextMenu(e, selection.sel.has(key) && selection.sel.size > 1 ? () => selectionMenu(picked) : items);
  };
  return { selection, dnd, picked, menu };
}

const viewItems = (view: View, setView: (v: View) => void): MenuItem => ({
  icon: view === 'list' ? LayoutGrid : List, label: view === 'list' ? 'Show as grid' : 'Show as list', action: () => setView(view === 'list' ? 'grid' : 'list'),
});

function useView(): [View, (v: View) => void] {
  const [view, setView] = useState(readView);
  return [view, (v) => { setView(v); saveView(v); }];
}

// right-clicks on the empty part of the page; items and the header have their own menus
const onBackground = (items: () => MenuItem[]) => (e: MouseEvent) => {
  const el = e.target as HTMLElement;
  if (el.closest('tr, [draggable=true], a, button, input, [role=toolbar]')) return;
  openContextMenu(e, items);
};

const dropOverlay = (over: boolean) => (
  <div className={cn(
    'pointer-events-none fixed inset-2 z-50 grid place-items-center rounded-md border-2 border-dashed border-brand bg-[color-mix(in_srgb,var(--bg)_70%,transparent)]',
    over ? 'opacity-100' : 'opacity-0',
  )}>
    <div className="flex items-center gap-2 rounded-md border bg-surface px-4 py-2.5"><Upload />{tr('Drop to upload')}</div>
  </div>
);

export function FilesPage({ folderId }: { folderId: string }) {
  const { data, error } = useQuery(queries.folder(folderId));
  const [q, setQuery] = useState('');
  const [rule, setRule] = useState<TagRule>(emptyRule);
  const { tags, byId: tagsById } = useTagMap();
  // tags deleted elsewhere stop filtering
  useEffect(() => {
    if (!tags.length && !ruleHasTags(rule)) return;
    const gone = [...rule.all, ...rule.any, ...rule.none].filter((id) => !tagsById[id]);
    if (gone.length && tags.length) setRule((r) => gone.reduce((acc, id) => cycleTag(acc, id, 'off'), r));
  }, [tags, tagsById, rule]);
  const tagged = ruleHasTags(rule);
  const filtering = !!q || tagged;
  const found = useQuery({ ...queries.search(q, rule), enabled: filtering, placeholderData: keepPreviousData });
  const [view, setView] = useView();
  const over = useDropUpload(folderId);
  const shown = filtering && found.data ? { folders: found.data.folders, files: found.data.files, isSearch: true }
    : data ? { folders: data.folders, files: data.files, isSearch: false } : { folders: [], files: [], isSearch: false };
  const { selection, dnd, picked, menu } = useItems(shown.folders, shown.files, folderId);
  useEffect(() => { if (found.error) fail(found.error); }, [found.error]);
  useTitle(data ? (data.path.length ? data.path[data.path.length - 1].name : 'Files') : undefined);

  if (error) return <div className={card}><Empty title="Can’t open this folder"><p>{error.message}</p></Empty></div>;
  if (!data) return <div className={pageLoading} />;

  const pick = async (directory: boolean) => {
    const files = await pickFiles({ directory });
    void uploads.add(files.map((file) => ({ file, path: directory ? file.webkitRelativePath || '' : '' })), folderId);
  };
  const last = data.path.length - 1;
  const here = last >= 0 ? data.path[last].name : 'Files';
  const pickTag = (id: string) => setRule((r) => cycleTag(r, id, 'in'));
  const saveSmart = () => smartFolderDialog({ seed: { ...rule, q }, name: [...rule.all, ...rule.any].map((id) => tagsById[id]?.name).filter(Boolean).join(' + ') });

  const pageMenu = (): MenuItem[] => [
    can('organize') && { icon: FolderPlus, label: 'New folder…', action: () => newFolder(folderId) },
    can('upload') && { icon: Upload, label: 'Upload files…', action: () => pick(false) },
    can('upload') && { icon: FolderUp, label: 'Upload a folder…', action: () => pick(true) },
    '-',
    (shown.folders.length + shown.files.length > 0) && { icon: CheckSquare, label: 'Select all', action: () => selection.all(true) },
    selection.active && { icon: X, label: 'Clear selection', action: selection.clear },
    selection.active && { sub: selectionMenu(picked), label: `With ${what(picked)}`, icon: Tags },
    '-',
    tagged && can('organize') && { icon: FolderSearch, label: 'Save filter as smart folder…', action: saveSmart },
    tagged && can('organize') && {
      icon: FolderInput, label: 'Gather results into a new folder…',
      action: () => gatherIntoFolder(shown.folders, shown.files, '', folderId),
    },
    can('organize') && { icon: FolderSearch, label: 'New smart folder…', action: () => smartFolderDialog({}) },
    '-',
    viewItems(view, setView),
    { icon: RefreshCw, label: 'Refresh', action: () => { changed(); refresh(['tags']); } },
    last >= 0 && { icon: Download, label: `Download “${here}” as zip`, action: () => download(`/api/folders/${folderId}/zip`) },
  ];

  return (
    <div className="min-h-[calc(100vh-120px)]" onContextMenu={onBackground(pageMenu)}>
      <ContextMenuHost />
      <div className={pageHead}>
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-center text-2xl font-semibold">
            {data.path.length
              ? <Link href="/" {...dnd.target('', 'Files')} className={crumb(dnd.over === '')}>{tr('Files')}</Link>
              : <span className="px-1 py-px text-fg">{tr('Files')}</span>}
            {data.path.map((f, i) => (
              <span key={f.id} className="contents">
                <span className="px-0.5 font-normal text-fg-3">/</span>
                {i === last
                  ? <span className="px-1 py-px text-fg">{f.name}</span>
                  : <Link href={`/folder/${f.id}`} {...dnd.target(f.id, f.name)} className={crumb(dnd.over === f.id)}>{f.name}</Link>}
              </span>
            ))}
          </div>
        </div>
        <Button onClick={()=>library()}>File tools</Button>
        <FileSearch onQuery={setQuery} />
        <TagFilter tags={tags} rule={rule} onChange={setRule} onSave={saveSmart} />
        <Segmented name="view" value={view} options={VIEWS} iconOnly onChange={setView} />
        {can('organize') ? <Button title={tr('New folder')} onClick={() => newFolder(folderId)}><FolderPlus /><span className={hideSm}>{tr('New folder')}</span></Button> : null}
        {can('upload') ? <Button size="icon" title={tr('Upload a folder')} onClick={() => pick(true)}><FolderUp /></Button> : null}
        {can('upload') ? <Button variant="primary" onClick={() => pick(false)}><Upload />{tr('Upload')}</Button> : null}
      </div>
      {can('upload') && (/iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)) ? (
        <p className="mb-3 text-sm text-fg-3">For large selections, drag photos from Photos onto this page or upload in smaller batches.</p>
      ) : null}
      {tagged ? (
        <div className="mb-3 flex flex-wrap items-center gap-2 text-md text-fg-2">
          <span>Everything tagged</span>
          <RuleSummary rule={rule} byId={tagsById} onRemove={(id) => setRule((r) => cycleTag(r, id, 'off'))} />
          <span className="text-fg-3">{q ? `matching “${q}”, ` : ''}in all folders</span>
          <Button variant="ghost" size="icon-sm" title="Stop filtering by tags" onClick={() => setRule((r) => ({ ...emptyRule(), q: r.q }))}><X /></Button>
          <span className="flex-1" />
          {can('organize') ? <Button size="sm" onClick={saveSmart}><FolderSearch /><span className={hideSm}>Save as smart folder</span></Button> : null}
        </div>
      ) : null}
      {selection.active ? <SelectionBar {...picked} /> : null}
      <Listing {...shown} tagged={tagged} view={view} s={selection} dnd={dnd} tags={tagsById} onTag={pickTag} menu={menu} />
      {dropOverlay(over)}
    </div>
  );
}

// a saved tag rule: lists what matches it, from every folder
export function SmartFolderPage({ id }: { id: string }) {
  const { data, error } = useQuery(queries.smartFolder(id));
  const { byId: tagsById } = useTagMap();
  const [view, setView] = useView();
  const [search, setSearch] = useState('');
  const needle = search.trim().toLowerCase();
  const match = <T extends { name: string }>(xs: T[]) => (needle ? xs.filter((x) => x.name.toLowerCase().includes(needle)) : xs);
  const folders = match(data?.folders || []);
  const files = match(data?.files || []);
  const { selection, dnd, picked, menu } = useItems(folders, files, '');
  useTitle(data?.smart.name);

  if (error) return <div className={card}><Empty title="Can’t open this smart folder"><p>{error.message}</p></Empty></div>;
  if (!data) return <div className={pageLoading} />;
  const smart: SmartFolder = data.smart;
  const remove = async () => { if (await deleteSmartFolder(smart)) navigate('/'); };
  const smartMenu = (): MenuItem[] => [
    can('organize') && { icon: Tags, label: 'Edit rule…', action: () => smartFolderDialog({ smart }) },
    can('organize') && { icon: Pencil, label: 'Rename…', action: () => renameSmartFolder(smart) },
    can('organize') && { icon: FolderInput, label: 'Gather into a real folder…', action: () => gatherIntoFolder(data.folders, data.files, smart.name) },
    (folders.length + files.length > 0) && { icon: CheckSquare, label: 'Select all', action: () => selection.all(true) },
    selection.active && { sub: selectionMenu(picked), label: `With ${what(picked)}`, icon: Tags },
    '-',
    viewItems(view, setView),
    { icon: RefreshCw, label: 'Refresh', action: () => refresh(['smart']) },
    '-',
    can('organize') && { icon: Trash2, label: 'Delete smart folder', danger: true, action: remove },
  ];

  return (
    <div className="min-h-[calc(100vh-120px)]" onContextMenu={onBackground(smartMenu)}>
      <ContextMenuHost />
      <div className={pageHead}>
        <div className="flex min-w-0 flex-1 items-center gap-2 text-2xl font-semibold">
          <FolderSearch className="size-5! flex-none text-fg-3" />
          <span className="truncate">{smart.name}</span>
        </div>
        <SearchInput className="w-[220px] max-lg:order-5 max-lg:w-full" placeholder="Filter by name" value={search} onChange={setSearch} />
        <Segmented name="view" value={view} options={VIEWS} iconOnly onChange={setView} />
        {can('organize') ? <Button onClick={() => smartFolderDialog({ smart })}><Pencil /><span className={hideSm}>Edit rule</span></Button> : null}
        <MenuButton items={smartMenu} />
      </div>
      <div className="mb-3 flex flex-wrap items-center gap-2 text-md text-fg-2">
        <span>{smart.rule.kind === 'files' ? 'Files' : smart.rule.kind === 'folders' ? 'Folders' : 'Everything'}{ruleHasTags(smart.rule) ? ' tagged' : ''}</span>
        <RuleSummary rule={smart.rule} byId={tagsById} />
        <span className="text-fg-3">· {plural(data.folders.length + data.files.length, 'item')}</span>
      </div>
      {selection.active ? <SelectionBar {...picked} /> : null}
      <Listing
        folders={folders} files={files} isSearch tagged view={view} s={selection} dnd={dnd} tags={tagsById}
        menu={menu}
        empty={ruleIsEmpty(smart.rule) ? (
          <Empty title="This smart folder has no rule"><p>Its tags were deleted. Edit it to pick new ones.</p></Empty>
        ) : (
          <Empty title={needle ? 'No matches' : 'Nothing matches yet'}>
            <p>{needle ? 'Nothing here has that in its name.' : 'Tagged items show up here.'}</p>
          </Empty>
        )}
      />
    </div>
  );
}
