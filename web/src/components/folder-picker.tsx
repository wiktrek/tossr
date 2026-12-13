import { useQuery } from '@tanstack/react-query';
import { Folder, HardDrive } from 'lucide-react';
import { useState } from 'react';
import { queries } from '@/lib/query';
import type { Folder as FolderT } from '@/lib/types';
import { openDialog, Modal } from './dialogs';
import { buttonVariants } from './ui/button';

function FolderTree({ exclude, selected, onSelect }: { exclude: string | null; selected: string; onSelect: (id: string) => void }) {
  const { data: tree } = useQuery(queries.tree());
  if (!tree) return <p className="text-fg-2">Loading…</p>;
  const children: Record<string, FolderT[]> = {};
  for (const f of tree) (children[f.parent_id] ||= []).push(f);
  const rows: { id: string; name: string; depth: number }[] = [{ id: '', name: 'Files (root)', depth: 0 }];
  const walk = (pid: string, depth: number) => {
    for (const f of children[pid] || []) {
      if (f.id === exclude) continue;
      rows.push({ id: f.id, name: f.name, depth });
      walk(f.id, depth + 1);
    }
  };
  walk('', 1);
  return (
    <div className="-mx-1.5 max-h-[50vh] overflow-auto">
      {rows.map((r) => {
        const Ic = r.id ? Folder : HardDrive;
        return (
          <button
            key={r.id} type="button"
            className={buttonVariants({ variant: r.id === selected ? 'picked' : 'ghost', block: true, className: 'justify-start!' })}
            style={{ paddingLeft: 10 + r.depth * 18 }}
            onClick={() => onSelect(r.id)}
          >
            <Ic />{r.name}
          </button>
        );
      })}
    </div>
  );
}

function PickerBody(props: { exclude: string | null; initial: string; onChange: (id: string) => void }) {
  const [sel, setSel] = useState(props.initial);
  return <FolderTree exclude={props.exclude} selected={sel} onSelect={(id) => { setSel(id); props.onChange(id); }} />;
}

// folder picker; resolves to a folder id ('' = root), or null when cancelled
export function pickFolder(title: string, { exclude = null as string | null, current = '', action = 'Move here' } = {}): Promise<string | null> {
  return new Promise((resolve) => {
    let selected = current;
    let result: string | null = null;
    openDialog((close) => (
      <Modal
        title={title} close={close} onClose={() => resolve(result)}
        actions={[{ label: 'Cancel' }, { label: action, primary: true, onClick: () => { result = selected; } }]}
      >
        <PickerBody exclude={exclude} initial={current} onChange={(id) => { selected = id; }} />
      </Modal>
    ));
  });
}

// "Files / a / b" for a folder id
export function folderPath(tree: FolderT[], id: string): string {
  const by = Object.fromEntries(tree.map((f) => [f.id, f]));
  const parts: string[] = [];
  let cur = id;
  while (cur && by[cur]) { parts.unshift(by[cur].name); cur = by[cur].parent_id; }
  return id ? parts.join(' / ') : 'Files';
}
