import { useQuery } from '@tanstack/react-query';
import { Ban, Check, FolderSearch, Minus, Palette, Pencil, Plus, Settings2, Tags, Trash2 } from 'lucide-react';
import { useEffect, useState, type CSSProperties, type KeyboardEvent, type MouseEvent } from 'react';
import { api } from '@/lib/api';
import { EXAMPLES, useExample } from '@/lib/examples';
import { plural } from '@/lib/format';
import { keys, queries, queryClient, refresh } from '@/lib/query';
import { navigate } from '@/lib/router';
import { can } from '@/lib/store';
import type { FileItem, Folder, SmartFolder, TagColor, TagColorName, TagInfo, TagRule } from '@/lib/types';
import { cn } from '@/lib/utils';
import { Empty, fail, Field, toast } from './common';
import { confirmDialog, inputDialog, Modal, openDialog } from './dialogs';
import type { MenuItem } from './menu';
import { Button, buttonVariants } from './ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from './ui/dropdown-menu';
import { Input } from './ui/input';

// Labels people put on their own files and folders. The listing carries tag ids;
// names and colours come from the tags query, so a rename shows everywhere at once.

// mid-tone colours that read on both the light and the dark theme
export const TAG_COLORS: Record<TagColorName, string> = {
  gray: '#8a8a9c', red: '#d2483e', orange: '#d9802e', yellow: '#c49a1c', green: '#3f9a5c',
  teal: '#27999a', blue: '#3d7fd6', purple: '#8c5ed6', pink: '#d14d92',
};
const COLOR_NAMES = Object.keys(TAG_COLORS) as TagColorName[];
const isNamed = (c: TagColor): c is TagColorName => c in TAG_COLORS;
const HEX = /^#[0-9a-f]{6}$/i;

// the CSS colour of a named or custom (#rrggbb) tag colour
export const colorValue = (c: TagColor) => (isNamed(c) ? TAG_COLORS[c] : HEX.test(c) ? c : TAG_COLORS.gray);

const tint = (c: TagColor) => ({ '--tag': colorValue(c) }) as CSSProperties;

const tagsChanged = () => refresh(['tags'], ['folder'], ['search'], ['smart']);

export type TagMap = Record<string, TagInfo>;

export function useTagMap(): { tags: TagInfo[]; byId: TagMap } {
  const { data = [] } = useQuery(queries.tags());
  return { tags: data, byId: Object.fromEntries(data.map((t) => [t.id, t])) };
}

// ---- display

const CHIP = 'inline-flex max-w-[160px] items-center gap-1 rounded-xs px-[5px] text-2xs leading-[17px] font-medium whitespace-nowrap '
  + 'bg-[color-mix(in_srgb,var(--tag)_16%,transparent)] text-[color-mix(in_srgb,var(--tag)_62%,var(--text))]';

export function TagChip({ tag, onClick, title }: { tag: Pick<TagInfo, 'name' | 'color'>; onClick?: (e: MouseEvent) => void; title?: string }) {
  const body = <span className="truncate">{tag.name}</span>;
  if (!onClick) return <span className={CHIP} style={tint(tag.color)} title={title}>{body}</span>;
  return (
    <button type="button" className={cn(CHIP, 'cursor-pointer hover:bg-[color-mix(in_srgb,var(--tag)_26%,transparent)]')} style={tint(tag.color)} title={title} onClick={onClick}>
      {body}
    </button>
  );
}

export const TagDot = ({ color, className }: { color: TagColor; className?: string }) => (
  <span className={cn('inline-block size-2 flex-none rounded-full bg-(--tag)', className)} style={tint(color)} />
);

// the chips of one item; past `max` the rest are counted
export function TagList({ ids, byId, max = 3, onPick, onMenu }: {
  ids?: string[]; byId: TagMap; max?: number; onPick?: (id: string) => void; onMenu?: (t: TagInfo, e: MouseEvent) => void;
}) {
  const tags = (ids || []).map((id) => byId[id]).filter(Boolean);
  if (!tags.length) return null;
  const rest = tags.slice(max);
  return (
    <span className="flex min-w-0 flex-none items-center gap-1">
      {tags.slice(0, max).map((t) => (
        <span key={t.id} className="contents" onContextMenu={onMenu ? (e) => onMenu(t, e) : undefined}>
          <TagChip tag={t} title={onPick ? `Show everything tagged “${t.name}”` : undefined}
            onClick={onPick ? (e) => { e.stopPropagation(); onPick(t.id); } : undefined} />
        </span>
      ))}
      {rest.length ? <span className="text-2xs text-fg-3" title={rest.map((t) => t.name).join(', ')}>+{rest.length}</span> : null}
    </span>
  );
}

// small coloured dots, for grid tiles
export function TagDots({ ids, byId }: { ids?: string[]; byId: TagMap }) {
  const tags = (ids || []).map((id) => byId[id]).filter(Boolean);
  if (!tags.length) return null;
  return (
    <span className="flex flex-none items-center gap-0.5" title={tags.map((t) => t.name).join(', ')}>
      {tags.slice(0, 5).map((t) => <TagDot key={t.id} color={t.color} />)}
    </span>
  );
}

// ---- creating

// new tags take the colour after the newest one's, so a fresh set isn't all one colour
const ROTATION: TagColorName[] = COLOR_NAMES.filter((c) => c !== 'gray');
function nextColor(tags: TagInfo[]): TagColorName {
  const last = [...tags].sort((a, b) => b.created_at - a.created_at)[0];
  return ROTATION[((last ? ROTATION.indexOf(last.color as TagColorName) : -1) + 1) % ROTATION.length];
}

async function createTag(name: string, color: TagColor): Promise<TagInfo> {
  const t = await api<TagInfo>('POST', '/api/tags', { name, color });
  queryClient.setQueryData<TagInfo[]>(queries.tags().queryKey, (cur) =>
    [...(cur || []), { ...t, files: 0, folders: 0 }].sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })));
  refresh(['tags']);
  return t;
}

// ---- choosing a colour: the preset swatches, then one for any colour

const swatch = (on: boolean) => cn(
  'relative grid size-6 flex-none cursor-pointer place-items-center rounded-full bg-(--tag) ring-offset-2 ring-offset-surface',
  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus',
  on ? 'ring-2 ring-fg' : 'hover:ring-2 hover:ring-border-strong',
);

export function ColorChooser({ value, onChange }: { value: TagColor; onChange: (c: TagColor) => void }) {
  const custom = !isNamed(value);
  return (
    <div className="flex flex-wrap items-center gap-2 py-0.5" role="radiogroup" aria-label="Colour">
      {COLOR_NAMES.map((c) => (
        <button key={c} type="button" role="radio" aria-checked={value === c} aria-label={c} title={c[0].toUpperCase() + c.slice(1)}
          className={swatch(value === c)} style={tint(c)} onClick={() => onChange(c)}>
          {value === c ? <Check className="size-3.5! stroke-3 text-white" /> : null}
        </button>
      ))}
      <label
        title="Custom colour"
        className={cn(swatch(custom), !custom && 'bg-[conic-gradient(#e5484d,#f0b429,#46a758,#12a5a5,#3e63dd,#8e4ec6,#e5484d)]')}
        style={custom ? tint(value) : undefined}
      >
        {/* the browser's own colour picker, laid invisibly over the swatch */}
        <input type="color" aria-label="Custom colour" className="absolute inset-0 size-full cursor-pointer rounded-full opacity-0"
          value={colorValue(value)} onChange={(e) => onChange(e.target.value)} />
        {custom ? <Check className="pointer-events-none size-3.5! stroke-3 text-white" /> : <Palette className="pointer-events-none size-3.5! text-white" />}
      </label>
    </div>
  );
}

// ---- tagging files and folders

type Mark = 'on' | 'off' | 'some';
export interface Tagged { folders: Folder[]; files: FileItem[] }

function initialMarks(items: Tagged): Record<string, Mark> {
  const all = [...items.folders, ...items.files];
  const count: Record<string, number> = {};
  for (const it of all) for (const id of it.tags || []) count[id] = (count[id] || 0) + 1;
  return Object.fromEntries(Object.entries(count).map(([id, n]) => [id, n === all.length ? 'on' : 'some']));
}

function TagPicker({ initial, onChange }: { initial: Record<string, Mark>; onChange: (m: Record<string, Mark>) => void }) {
  const { data: tags } = useQuery(queries.tags());
  const [marks, setMarks] = useState(initial);
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  // colour for a tag made here; until one is picked, the next in the rotation
  const [picked, setPicked] = useState<TagColor | null>(null);
  const newColor = picked ?? nextColor(tags || []);
  const set = (id: string, m: Mark) => { const next = { ...marks, [id]: m }; setMarks(next); onChange(next); };
  const toggle = (id: string) => set(id, (marks[id] || 'off') === 'on' ? 'off' : 'on');

  const needle = text.trim().toLowerCase();
  const shown = (tags || []).filter((t) => t.name.toLowerCase().includes(needle));
  const exact = (tags || []).find((t) => t.name.toLowerCase() === needle);

  async function add() {
    if (!needle || busy) return;
    if (exact) { set(exact.id, 'on'); setText(''); return; }
    setBusy(true);
    try {
      const t = await createTag(text, newColor);
      set(t.id, 'on'); setText(''); setPicked(null);
    } catch (e) { fail(e); } finally { setBusy(false); }
  }
  const onKey = (e: KeyboardEvent) => {
    // Enter here adds a tag; it must not save the dialog
    if (e.key === 'Enter') { e.preventDefault(); void add(); }
  };

  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex gap-2">
        <Input autoFocus placeholder={can('organize') ? 'Find or create a tag' : 'Find a tag'} aria-label="Find or create a tag" maxLength={40}
          value={text} onChange={(e) => setText(e.target.value)} onKeyDown={onKey} />
        {needle && !exact ? <Button type="button" disabled={busy} onClick={add}><Plus />Create</Button> : null}
      </div>
      {needle && !exact ? (
        <div className="flex flex-col gap-2 rounded-md border border-border bg-surface-2 px-3 py-2.5">
          <div className="flex items-center gap-2 text-md text-fg-2">New tag <TagChip tag={{ name: text.trim(), color: newColor }} /></div>
          <ColorChooser value={newColor} onChange={setPicked} />
        </div>
      ) : null}
      {!tags ? <p className="text-fg-2">Loading…</p> : !tags.length ? (
        <p className="text-fg-3">No tags yet. Type a name to create one.</p>
      ) : (
        <div className="-mx-1.5 max-h-[45vh] overflow-auto" role="group" aria-label="Tags">
          {shown.map((t) => {
            const m = marks[t.id] || 'off';
            return (
              <button key={t.id} type="button" role="checkbox" aria-checked={m === 'on' ? true : m === 'some' ? 'mixed' : false}
                className={buttonVariants({ variant: 'ghost', block: true, className: 'justify-start! gap-2.5!' })} onClick={() => toggle(t.id)}>
                <span className={cn(
                  'grid size-4 flex-none place-items-center rounded-xs border [&_svg]:size-3! [&_svg]:stroke-3',
                  m === 'off' ? 'border-border-strong' : 'border-brand bg-brand text-white',
                )}>
                  {m === 'on' ? <Check /> : m === 'some' ? <Minus /> : null}
                </span>
                <TagChip tag={t} />
              </button>
            );
          })}
          {!shown.length ? <p className="px-1.5 text-fg-3">Press Enter to create “{text.trim()}”.</p> : null}
        </div>
      )}
    </div>
  );
}

// choose the tags of one or more items, then save the difference
export function tagItemsDialog(items: Tagged) {
  const n = items.folders.length + items.files.length;
  if (!n) return;
  const initial = initialMarks(items);
  let marks = initial;
  const title = n === 1 ? `Tags for “${(items.folders[0] || items.files[0]).name}”` : `Tags for ${n} items`;
  openDialog((close) => (
    <Modal
      title={title} close={close}
      actions={[{ label: 'Cancel' }, {
        label: 'Save', primary: true, submit: true,
        onClick: async () => {
          const add = Object.keys(marks).filter((id) => marks[id] === 'on' && initial[id] !== 'on');
          const remove = Object.keys(marks).filter((id) => marks[id] === 'off' && initial[id] && initial[id] !== 'off');
          if (!add.length && !remove.length) return;
          await api('POST', '/api/tags/apply', { add, remove, files: items.files.map((f) => f.id), folders: items.folders.map((f) => f.id) });
          tagsChanged();
          toast(n === 1 ? 'Tags saved' : `Tags saved on ${n} items`);
        },
      }]}
    >
      <TagPicker initial={initial} onChange={(m) => { marks = m; }} />
    </Modal>
  ));
}

// ---- managing tags

// name and colour of a tag, with a live preview; used to create and to edit
function TagForm({ initial, withName, onChange }: {
  initial: { name: string; color: TagColor }; withName: boolean; onChange: (v: { name: string; color: TagColor }) => void;
}) {
  const exTag = useExample(EXAMPLES.tag);
  const [v, setV] = useState(initial);
  const update = (p: Partial<typeof v>) => { const next = { ...v, ...p }; setV(next); onChange(next); };
  return (
    <div className="flex flex-col gap-3.5">
      {withName ? (
        <Field label="Name">
          <Input required autoFocus maxLength={40} placeholder={`e.g. ${exTag}`} value={v.name} onChange={(e) => update({ name: e.target.value })} />
        </Field>
      ) : null}
      <div className="flex flex-col gap-1.5">
        <span className="text-md text-fg-2">Colour</span>
        <ColorChooser value={v.color} onChange={(color) => update({ color })} />
      </div>
      <div className="flex items-center gap-2 text-md text-fg-3">Preview <TagChip tag={{ name: v.name.trim() || 'Tag', color: v.color }} /></div>
    </div>
  );
}

function tagFormDialog(title: string, action: string, initial: { name: string; color: TagColor }, withName: boolean): Promise<{ name: string; color: TagColor } | null> {
  return new Promise((resolve) => {
    let cur = initial;
    let result: typeof cur | null = null;
    openDialog((close) => (
      <Modal
        title={title} close={close} onClose={() => resolve(result)}
        actions={[{ label: 'Cancel' }, { label: action, primary: true, submit: true, onClick: () => { if (!cur.name.trim()) return false; result = { ...cur, name: cur.name.trim() }; } }]}
      >
        <TagForm initial={initial} withName={withName} onChange={(v) => { cur = v; }} />
      </Modal>
    ));
  });
}

export async function renameTag(t: TagInfo) {
  const name = await inputDialog('Rename tag', 'Name', t.name, { placeholder: 'e.g. Work, Holiday 2026' });
  if (!name || name === t.name) return;
  try { await api('PATCH', `/api/tags/${t.id}`, { name }); tagsChanged(); } catch (e) { fail(e); }
}

export async function recolorTag(t: TagInfo) {
  const color = (await tagFormDialog(`Colour of “${t.name}”`, 'Save', t, false))?.color;
  if (!color || color === t.color) return;
  try { await api('PATCH', `/api/tags/${t.id}`, { color }); tagsChanged(); } catch (e) { fail(e); }
}

export async function deleteTag(t: TagInfo, onDeleted?: (id: string) => void) {
  const used = t.files + t.folders;
  const text = used ? `It comes off ${plural(used, 'item')}. The files and folders themselves stay.` : 'Nothing has this tag yet.';
  if (!(await confirmDialog(`Delete the tag “${t.name}”?`, text))) return;
  try { await api('DELETE', `/api/tags/${t.id}`); tagsChanged(); onDeleted?.(t.id); toast('Tag deleted'); } catch (e) { fail(e); }
}

const usage = (t: TagInfo) => (t.files + t.folders ? plural(t.files + t.folders, 'item') : 'unused');

function TagManager({ onDeleted }: { onDeleted?: (id: string) => void }) {
  const { data: tags } = useQuery(queries.tags());
  const [busy, setBusy] = useState(false);
  if (!tags) return <p className="text-fg-2">Loading…</p>;
  const iconBtn = buttonVariants({ variant: 'ghost', size: 'icon-sm' });
  const create = async () => {
    const v = await tagFormDialog('New tag', 'Create', { name: '', color: nextColor(tags) }, true);
    if (!v) return;
    setBusy(true);
    try { await createTag(v.name, v.color); } catch (e) { fail(e); } finally { setBusy(false); }
  };
  return (
    <div className="flex flex-col gap-2">
      {tags.length ? (
        <ul className="-mx-1.5 max-h-[50vh] overflow-auto">
          {tags.map((t) => (
            <li key={t.id} className="flex items-center gap-2 rounded-sm px-1.5 py-1 hover:bg-surface-2">
              <TagChip tag={t} />
              <span className="flex-1 text-sm text-fg-3">{usage(t)}</span>
              <button type="button" className={iconBtn} title="Rename" onClick={() => renameTag(t)}><Pencil /></button>
              <button type="button" className={iconBtn} title="Change colour" onClick={() => recolorTag(t)}><Palette /></button>
              <button type="button" className={cn(iconBtn, 'text-danger')} title="Delete" onClick={() => deleteTag(t, onDeleted)}><Trash2 /></button>
            </li>
          ))}
        </ul>
      ) : <Empty title="No tags yet" className="py-4" />}
      <Button type="button" className="self-start" disabled={busy} onClick={create}><Plus />New tag</Button>
    </div>
  );
}

export function manageTagsDialog(onDeleted?: (id: string) => void) {
  openDialog((close) => (
    <Modal title="Tags" close={close} actions={[{ label: 'Done', primary: true }]}>
      <TagManager onDeleted={onDeleted} />
    </Modal>
  ));
}

// ---- quick tagging from a menu

const cachedTags = () => queryClient.getQueryData<TagInfo[]>(keys.tags) || [];

async function applyTags(items: Tagged, add: string[], remove: string[]) {
  try {
    await api('POST', '/api/tags/apply', { add, remove, files: items.files.map((f) => f.id), folders: items.folders.map((f) => f.id) });
    tagsChanged();
  } catch (e) { fail(e); }
}

// a "Tags" submenu: tick a tag to put it on (or take it off) every item at once
export function tagSubmenu(items: Tagged): MenuItem {
  if (!can('organize')) return null;
  const marks = initialMarks(items);
  const tags = cachedTags();
  return {
    icon: Tags, label: 'Tags',
    sub: [
      ...tags.slice(0, 30).map((t): MenuItem => ({
        label: t.name, dot: colorValue(t.color), checked: marks[t.id] === 'on' ? true : marks[t.id] === 'some' ? 'mixed' : false,
        action: () => (marks[t.id] === 'on' ? applyTags(items, [], [t.id]) : applyTags(items, [t.id], [])),
      })),
      tags.length ? '-' : null,
      { icon: Plus, label: tags.length > 30 ? 'More tags…' : 'New tag…', action: () => tagItemsDialog(items) },
    ],
  };
}

// the right-click menu of a tag chip
export function tagMenu(t: TagInfo, onShow?: (id: string) => void): MenuItem[] {
  return [
    onShow && { icon: Tags, label: `Show everything tagged “${t.name}”`, action: () => onShow(t.id) },
    can('organize') && { icon: FolderSearch, label: 'New smart folder from this tag', action: () => smartFolderDialog({ seed: { ...emptyRule(), all: [t.id] }, name: t.name }) },
    '-',
    can('organize') && { icon: Pencil, label: 'Rename tag', action: () => renameTag(t) },
    can('organize') && { icon: Palette, label: 'Change colour', action: () => recolorTag(t) },
    '-',
    can('organize') && { icon: Trash2, label: 'Delete tag', danger: true, action: () => deleteTag(t) },
  ];
}

// ---- tag rules: the filter beside the search box, and smart folders

export const emptyRule = (): TagRule => ({ all: [], any: [], none: [], q: '', kind: '' });
export const ruleIsEmpty = (r: TagRule) => !r.all.length && !r.any.length && !r.none.length && !r.q;
export const ruleHasTags = (r: TagRule) => !!(r.all.length || r.any.length || r.none.length);

// the tags a rule wants are kept in `all` or `any`, depending on whether every one or any one must match
type Mode = 'all' | 'any';
const ruleMode = (r: TagRule): Mode => (r.any.length && !r.all.length ? 'any' : 'all');
const wanted = (r: TagRule) => [...r.all, ...r.any];
type TagState = 'in' | 'out' | 'off';
const stateOf = (r: TagRule, id: string): TagState => (wanted(r).includes(id) ? 'in' : r.none.includes(id) ? 'out' : 'off');

function setMode(r: TagRule, m: Mode): TagRule {
  const w = wanted(r);
  return { ...r, all: m === 'all' ? w : [], any: m === 'any' ? w : [] };
}

// off → wanted → left out → off
export function cycleTag(r: TagRule, id: string, to?: TagState): TagRule {
  const cur = stateOf(r, id);
  const next = to ?? (cur === 'off' ? 'in' : cur === 'in' ? 'out' : 'off');
  const m = ruleMode(r);
  const w = wanted(r).filter((x) => x !== id);
  const none = r.none.filter((x) => x !== id);
  if (next === 'in') w.push(id);
  if (next === 'out') none.push(id);
  return { ...r, all: m === 'all' ? w : [], any: m === 'any' ? w : [], none };
}

// "Invoices and 2026, not Paid"
export function RuleSummary({ rule, byId, onRemove }: { rule: TagRule; byId: TagMap; onRemove?: (id: string) => void }) {
  const w = wanted(rule).map((id) => byId[id]).filter(Boolean);
  const out = rule.none.map((id) => byId[id]).filter(Boolean);
  const join = ruleMode(rule) === 'all' ? 'and' : 'or';
  const chip = (t: TagInfo, not: boolean) => (
    <span key={(not ? '-' : '+') + t.id} className={cn('inline-flex items-center', not && '[&>span]:line-through')}>
      <TagChip tag={t} title={onRemove ? 'Remove from the filter' : undefined} onClick={onRemove ? (e) => { e.stopPropagation(); onRemove(t.id); } : undefined} />
    </span>
  );
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      {w.map((t, i) => <span key={t.id} className="contents">{i > 0 ? <span className="text-fg-3">{join}</span> : null}{chip(t, false)}</span>)}
      {out.length ? <span className="text-fg-3">{w.length ? 'but not' : 'not'}</span> : null}
      {out.map((t, i) => <span key={t.id} className="contents">{i > 0 ? <span className="text-fg-3">or</span> : null}{chip(t, true)}</span>)}
      {rule.q ? <span className="text-fg-3">{w.length || out.length ? 'named' : 'Named'} “{rule.q}”</span> : null}
    </span>
  );
}

const stateIcon = (s: TagState) => (s === 'in' ? <Check className="size-3.5" /> : s === 'out' ? <Ban className="size-3.5 text-danger" /> : null);

// a dropdown next to the search box: click a tag to show only items with it,
// click again to hide items with it instead
export function TagFilter({ tags, rule, onChange, onSave }: {
  tags: TagInfo[]; rule: TagRule; onChange: (r: TagRule) => void; onSave?: () => void;
}) {
  if (!tags.length && !can('organize')) return null;
  const mode = ruleMode(rule);
  const active = ruleHasTags(rule);
  const keep = (fn: () => void) => (e: Event) => { e.preventDefault(); fn(); };
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="icon" title="Filter by tags" aria-label="Filter by tags" className={active ? 'border-brand!' : undefined}><Tags /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-[70vh] w-[250px] overflow-auto">
        {tags.length ? (
          <>
            <div className="px-2 pt-1 pb-1.5 text-xs text-fg-3">Click once to include, twice to exclude.</div>
            <div className="mx-1 mb-1 flex rounded-sm border border-border-strong text-sm">
              {(['all', 'any'] as const).map((m) => (
                <button key={m} type="button"
                  className={cn('flex-1 cursor-pointer px-2 py-0.5', m === 'any' && 'border-l border-border-strong', mode === m ? 'bg-select font-medium text-fg' : 'text-fg-2')}
                  onClick={() => onChange(setMode(rule, m))}>
                  {m === 'all' ? 'Has all' : 'Has any'}
                </button>
              ))}
            </div>
          </>
        ) : null}
        {tags.map((t) => {
          const st = stateOf(rule, t.id);
          return (
            <DropdownMenuItem key={t.id} onSelect={keep(() => onChange(cycleTag(rule, t.id)))}
              onContextMenu={(e) => { e.preventDefault(); onChange(cycleTag(rule, t.id, st === 'out' ? 'off' : 'out')); }}>
              <TagDot color={t.color} />
              <span className={cn('min-w-0 flex-1 truncate', st === 'out' && 'text-fg-3 line-through')}>{t.name}</span>
              {st !== 'off' ? stateIcon(st) : <span className="text-xs text-fg-3">{t.files + t.folders}</span>}
            </DropdownMenuItem>
          );
        })}
        {!tags.length ? <div className="px-2 py-1.5 text-fg-3">No tags yet</div> : null}
        {active ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => onChange({ ...emptyRule(), q: rule.q })}><Minus />Clear tag filter</DropdownMenuItem>
            {onSave && can('organize') ? <DropdownMenuItem onSelect={onSave}><FolderSearch />Save as smart folder…</DropdownMenuItem> : null}
          </>
        ) : null}
        {can('organize') ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => manageTagsDialog((id) => onChange(cycleTag(rule, id, 'off')))}><Settings2 />Manage tags…</DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

// ---- smart folders: a saved rule, listed in the sidebar, that fills itself

function useDebounced<T>(value: T, ms: number) {
  const [v, setV] = useState(value);
  useEffect(() => { const t = setTimeout(() => setV(value), ms); return () => clearTimeout(t); }, [value, ms]);
  return v;
}

const KINDS: [TagRule['kind'], string][] = [['', 'Files and folders'], ['files', 'Files only'], ['folders', 'Folders only']];

function RuleEditor({ initial, onChange }: { initial: { name: string; rule: TagRule }; onChange: (v: { name: string; rule: TagRule }) => void }) {
  const exSmart = useExample(EXAMPLES.smart);
  const exSearch = useExample(EXAMPLES.search);
  const { data: tags = [] } = useQuery(queries.tags());
  const [v, setV] = useState(initial);
  const update = (p: Partial<typeof v>) => { const next = { ...v, ...p }; setV(next); onChange(next); };
  const rule = v.rule;
  const mode = ruleMode(rule);
  const debounced = useDebounced(rule, 250);
  const preview = useQuery({ ...queries.search(debounced.q, debounced), enabled: !ruleIsEmpty(debounced) });
  const seg = (on: boolean, first: boolean) => cn('flex-1 cursor-pointer px-3 py-1', !first && 'border-l border-border-strong', on ? 'bg-select font-medium text-fg' : 'text-fg-2');

  return (
    <div className="flex flex-col gap-3.5">
      <Field label="Name">
        <Input required autoFocus maxLength={80} placeholder={`e.g. ${exSmart}`} value={v.name} onChange={(e) => update({ name: e.target.value })} />
      </Field>
      <div className="flex flex-col gap-1.5">
        <div className="flex items-center gap-2">
          <span className="flex-1 text-md text-fg-2">Tags</span>
          <div className="flex overflow-hidden rounded-sm border border-border-strong text-sm" role="radiogroup" aria-label="Match">
            <button type="button" role="radio" aria-checked={mode === 'all'} className={seg(mode === 'all', true)} onClick={() => update({ rule: setMode(rule, 'all') })}>Has all</button>
            <button type="button" role="radio" aria-checked={mode === 'any'} className={seg(mode === 'any', false)} onClick={() => update({ rule: setMode(rule, 'any') })}>Has any</button>
          </div>
        </div>
        {tags.length ? (
          <div className="flex max-h-[30vh] flex-wrap gap-1.5 overflow-auto rounded-md border border-border bg-surface-2 p-2">
            {tags.map((t) => {
              const st = stateOf(rule, t.id);
              return (
                <button key={t.id} type="button" title={st === 'off' ? 'Click to require, again to exclude' : st === 'in' ? 'Required: click to exclude' : 'Excluded: click to clear'}
                  className={cn(
                    'inline-flex cursor-pointer items-center gap-1 rounded-sm border px-1.5 py-0.5 text-sm',
                    st === 'in' ? 'border-brand bg-surface' : st === 'out' ? 'border-danger bg-surface text-fg-3 line-through' : 'border-transparent opacity-70 hover:opacity-100',
                  )}
                  onClick={() => update({ rule: cycleTag(rule, t.id) })}>
                  <TagDot color={t.color} />{t.name}{stateIcon(st)}
                </button>
              );
            })}
          </div>
        ) : <p className="text-fg-3">No tags yet.</p>}
        <span className="text-xs text-fg-3">Click once to include, twice to exclude.</span>
      </div>
      <div className="grid grid-cols-2 gap-3 max-sm:grid-cols-1">
        <Field label="Name contains">
          <Input maxLength={200} placeholder={`Optional, e.g. ${exSearch}`} value={rule.q} onChange={(e) => update({ rule: { ...rule, q: e.target.value } })} />
        </Field>
        <Field label="Show">
          <select className="h-8 rounded-sm border border-border-strong bg-surface px-2 text-md" value={rule.kind}
            onChange={(e) => update({ rule: { ...rule, kind: e.target.value as TagRule['kind'] } })}>
            {KINDS.map(([k, l]) => <option key={k} value={k}>{l}</option>)}
          </select>
        </Field>
      </div>
      <p className="text-md text-fg-2">
        {ruleIsEmpty(rule) ? 'Pick at least one tag, or some text to match.'
          : preview.data ? `Right now this matches ${[
            rule.kind !== 'folders' && plural(preview.data.files.length, 'file'),
            rule.kind !== 'files' && plural(preview.data.folders.length, 'folder'),
          ].filter(Boolean).join(' and ')}.` : preview.error ? preview.error.message : 'Counting…'}
      </p>
    </div>
  );
}

// create a smart folder (from `seed`, e.g. the current filter) or edit one; opens it when created
export function smartFolderDialog({ smart, seed, name = '' }: { smart?: SmartFolder; seed?: TagRule; name?: string }) {
  let cur = { name: smart?.name ?? name, rule: smart?.rule ?? seed ?? emptyRule() };
  openDialog((close) => (
    <Modal
      title={smart ? `Edit “${smart.name}”` : 'New smart folder'} close={close}
      actions={[{ label: 'Cancel' }, {
        label: smart ? 'Save' : 'Create', primary: true, submit: true,
        onClick: async () => {
          if (!cur.name.trim() || ruleIsEmpty(cur.rule)) { toast(ruleIsEmpty(cur.rule) ? 'Pick at least one tag' : 'Give it a name'); return false; }
          const body = { name: cur.name.trim(), rule: { ...cur.rule, q: cur.rule.q.trim() } };
          const saved = smart
            ? await api<SmartFolder>('PATCH', `/api/smart-folders/${smart.id}`, body)
            : await api<SmartFolder>('POST', '/api/smart-folders', body);
          refresh(['smart']);
          if (!smart) navigate(`/smart/${saved.id}`);
        },
      }]}
    >
      <p className="-mt-1 text-fg-2">Shows every item with matching tags, from any folder.</p>
      <RuleEditor initial={cur} onChange={(v) => { cur = v; }} />
    </Modal>
  ));
}

export async function renameSmartFolder(s: SmartFolder) {
  const name = await inputDialog('Rename smart folder', 'Name', s.name, { placeholder: 'e.g. Unpaid invoices' });
  if (!name || name === s.name) return;
  try { await api('PATCH', `/api/smart-folders/${s.id}`, { name }); refresh(['smart']); } catch (e) { fail(e); }
}

export async function deleteSmartFolder(s: SmartFolder) {
  if (!(await confirmDialog(`Delete the smart folder “${s.name}”?`, 'Only the saved filter goes. The files and folders it lists stay where they are.'))) return false;
  try { await api('DELETE', `/api/smart-folders/${s.id}`); refresh(['smart']); toast('Smart folder deleted'); return true; } catch (e) { fail(e); return false; }
}
