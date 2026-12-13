import { EllipsisVertical, type LucideIcon } from 'lucide-react';
import { useState } from 'react';
import { buttonVariants } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';

// Kept apart from common.tsx so public pages don't load the dropdown code.

// ---- "more" menu (shadcn DropdownMenu)

export type MenuItem = { icon: LucideIcon; label: string; action: () => unknown; danger?: boolean } | '-' | null | false | undefined;

// `className` is added to the trigger, e.g. REVEAL for buttons that show on hover
export function MenuButton({ items, className }: { items: () => MenuItem[]; className?: string }) {
  const [open, setOpen] = useState(false);
  // build the list only when opened: items can depend on permissions and state
  const list = open ? tidy(items()) : [];
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <button className={buttonVariants({ variant: 'ghost', size: 'icon-sm', className })} title="More" aria-label="More actions" onClick={(e) => e.stopPropagation()}>
          <EllipsisVertical />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" onClick={(e) => e.stopPropagation()}>
        {list.map((it, i) => it === '-'
          ? <DropdownMenuSeparator key={i} />
          : (
            <DropdownMenuItem key={i} variant={it.danger ? 'destructive' : 'default'} onSelect={() => { void it.action(); }}>
              <it.icon />{it.label}
            </DropdownMenuItem>
          ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

// drop hidden items, then separators that would lead, trail or double up
function tidy(items: MenuItem[]) {
  const shown = items.filter((x): x is Exclude<MenuItem, null | false | undefined> => !!x);
  return shown.filter((it, i, a) => it !== '-' || (i > 0 && i < a.length - 1 && a[i + 1] !== '-'));
}

