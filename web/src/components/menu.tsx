import { tr } from '@/lib/language';
import { Check, EllipsisVertical, Minus, type LucideIcon } from 'lucide-react';
import { useEffect, useState, type CSSProperties, type MouseEvent, type ReactElement } from 'react';
import { buttonVariants } from '@/components/ui/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';

// Kept apart from common.tsx so public pages don't load the dropdown code.

// An entry of a "more" menu or a right-click menu:
// - an action, optionally ticked (`checked`, 'mixed' for some of several) or marked with a colour dot;
//   `keepOpen` leaves the menu open after it runs, for toggles;
// - a submenu (`sub`);
// - '-' for a separator; null/false/undefined entries are skipped, so items can be conditional.
export type MenuAction = {
  icon?: LucideIcon; label: string; action: () => unknown; danger?: boolean;
  checked?: boolean | 'mixed'; dot?: string; hint?: string; keepOpen?: boolean;
};
export type MenuSub = { icon?: LucideIcon; label: string; sub: MenuItem[] };
export type MenuItem = MenuAction | MenuSub | '-' | null | false | undefined;
type Shown = Exclude<MenuItem, null | false | undefined>;

// drop hidden items, then separators that would lead, trail or double up
export function tidy(items: MenuItem[]): Shown[] {
  const shown = items.filter((x): x is Shown => !!x && (x === '-' || !('sub' in x) || tidy(x.sub).length > 0));
  return shown.filter((it, i, a) => it !== '-' || (i > 0 && i < a.length - 1 && a[i + 1] !== '-'));
}

function Lead({ it }: { it: MenuAction | MenuSub }) {
  if ('checked' in it && it.checked !== undefined) {
    return <span className="grid size-4 flex-none place-items-center [&_svg]:size-3.5!">{it.checked === 'mixed' ? <Minus /> : it.checked ? <Check /> : null}</span>;
  }
  if ('dot' in it && it.dot) return <span className="inline-block size-2.5 flex-none rounded-full bg-(--dot)" style={{ '--dot': it.dot } as CSSProperties} />;
  return it.icon ? <it.icon /> : <span className="size-4 flex-none" />;
}

function Entries({ items }: { items: Shown[] }) {
  return items.map((it, i) => {
    if (it === '-') return <DropdownMenuSeparator key={i} />;
    if ('sub' in it) {
      return (
        <DropdownMenuSub key={i}>
          <DropdownMenuSubTrigger><Lead it={it} />{tr(it.label)}</DropdownMenuSubTrigger>
          <DropdownMenuSubContent onClick={(e) => e.stopPropagation()}><Entries items={tidy(it.sub)} /></DropdownMenuSubContent>
        </DropdownMenuSub>
      );
    }
    return (
      <DropdownMenuItem
        key={i} variant={it.danger ? 'destructive' : 'default'}
        onSelect={(e) => { if (it.keepOpen) e.preventDefault(); void it.action(); }}
        // releasing the right button that opened a context menu must not pick the item under it
        onPointerUp={(e) => { if (e.button === 2) e.preventDefault(); }}
      >
        <Lead it={it} /><span className="min-w-0 flex-1 truncate">{tr(it.label)}</span>
        {it.hint ? <span className="pl-3 text-xs text-fg-3">{it.hint}</span> : null}
      </DropdownMenuItem>
    );
  });
}

// ---- "more" menu (shadcn DropdownMenu)

// `className` is added to the trigger, e.g. REVEAL for buttons that show on hover;
// `trigger` replaces the "more" button with any element that forwards a ref
export function MenuButton({ items, className, trigger, side, align = 'end' }: {
  items: () => MenuItem[]; className?: string; trigger?: ReactElement; side?: 'top' | 'bottom' | 'left' | 'right'; align?: 'start' | 'center' | 'end';
}) {
  const [open, setOpen] = useState(false);
  // build the list only when opened: items can depend on permissions and state
  const list = open ? tidy(items()) : [];
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        {trigger ?? (
          <button className={buttonVariants({ variant: 'ghost', size: 'icon-sm', className })} title="More" aria-label="More actions" onClick={(e) => e.stopPropagation()}>
            <EllipsisVertical />
          </button>
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent side={side} align={align} onClick={(e) => e.stopPropagation()}>
        <Entries items={list} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

// ---- right-click menu: the same menu, opened where the pointer is

interface Ctx { x: number; y: number; items: () => MenuItem[]; n: number }
let show: ((c: Ctx) => void) | null = null;
let count = 0;

// Opens a menu at the pointer instead of the browser's own. With nothing to
// show, or with Shift held, the browser's menu appears as usual.
export function openContextMenu(e: MouseEvent, items: () => MenuItem[]) {
  if (!show || e.shiftKey || !tidy(items()).length) return;
  e.preventDefault();
  e.stopPropagation();
  let { clientX: x, clientY: y } = e;
  // opened from the keyboard (menu key, Shift+F10): place it under the element
  if (!x && !y) {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    x = r.left + 16; y = r.top + r.height / 2;
  }
  show({ x, y, items, n: ++count });
}

// Rendered once by a page that uses openContextMenu.
export function ContextMenuHost() {
  const [ctx, setCtx] = useState<Ctx | null>(null);
  useEffect(() => {
    show = setCtx;
    const close = () => setCtx(null);
    window.addEventListener('scroll', close, true);
    window.addEventListener('resize', close);
    return () => {
      if (show === setCtx) show = null;
      window.removeEventListener('scroll', close, true);
      window.removeEventListener('resize', close);
    };
  }, []);
  const list = ctx ? tidy(ctx.items()) : [];
  return (
    // non-modal, so a right-click elsewhere closes this menu and opens the next one
    <DropdownMenu key={ctx?.n} open={!!ctx} onOpenChange={(o) => { if (!o) setCtx(null); }} modal={false}>
      <DropdownMenuTrigger asChild>
        <span aria-hidden className="pointer-events-none fixed size-0" style={{ left: ctx?.x ?? 0, top: ctx?.y ?? 0 }} />
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start" side="bottom" sideOffset={2} collisionPadding={8} className="max-w-[280px]"
        onClick={(e) => e.stopPropagation()} onContextMenu={(e) => e.preventDefault()}
        // keep focus where it was; the trigger is just a point on the screen
        onCloseAutoFocus={(e) => e.preventDefault()}
      >
        <Entries items={list} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
