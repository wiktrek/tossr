import type { ComponentProps } from 'react';
import { cn } from '@/lib/utils';

const BOX = 'rounded-sm border border-border-strong outline-none focus:border-focus focus:shadow-[inset_0_0_0_1px_var(--focus)]';

// `auto`: as wide as its content instead of the full row; `code`: monospace on a muted
// background (links and keys to copy); `icon`: room for a leading icon
export function inputClass({ auto = false, code = false, icon = false, className }: { auto?: boolean; code?: boolean; icon?: boolean; className?: string } = {}) {
  return cn(
    BOX, 'h-8',
    auto ? 'w-auto' : 'w-full',
    code ? 'bg-surface-2 font-mono text-sm' : 'bg-surface',
    icon ? 'pr-[9px] pl-[30px]' : 'px-[9px]',
    className,
  );
}

type InputOpts = { auto?: boolean; code?: boolean; icon?: boolean };

export function Input({ auto, code, icon, className, ...props }: ComponentProps<'input'> & InputOpts) {
  return <input className={inputClass({ auto, code, icon, className })} {...props} />;
}

export function Select({ auto, className, ...props }: ComponentProps<'select'> & { auto?: boolean }) {
  return <select className={inputClass({ auto, className })} {...props} />;
}

export function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
  return <textarea className={cn(BOX, 'min-h-[72px] w-full resize-y bg-surface px-[9px] py-[7px]', className)} {...props} />;
}
