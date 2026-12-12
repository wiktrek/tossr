import type { FormEvent, ReactNode } from 'react';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { cn } from '@/lib/utils';

// The Radix dialog lives in its own chunk, so it stays out of the startup bundle.
export default function ModalFrame({ title, size, footer, children, onDismiss, onSubmit }: {
  title: ReactNode;
  size?: 'wide' | 'preview';
  footer?: ReactNode;
  children?: ReactNode;
  onDismiss: () => void;
  onSubmit: (e: FormEvent) => void;
}) {
  return (
    <Dialog open onOpenChange={(o) => { if (!o) onDismiss(); }}>
      <DialogContent
        className={cn('modal', size)}
        onOpenAutoFocus={(e) => {
          // focus (and select) the first text field instead of the first button
          const el = e.currentTarget as HTMLElement;
          const first = el.querySelector<HTMLInputElement | HTMLTextAreaElement>('input:not([type=checkbox]):not([type=radio]):not([readonly]), textarea');
          if (!first) return;
          e.preventDefault();
          first.focus();
          if (first.dataset.select !== 'no') first.select();
        }}
      >
        <form method="dialog" onSubmit={onSubmit} className="flex min-h-0 flex-col">
          <DialogHeader><DialogTitle>{title}</DialogTitle></DialogHeader>
          <div className="modal-body">{children}</div>
          {footer && <DialogFooter>{footer}</DialogFooter>}
        </form>
      </DialogContent>
    </Dialog>
  );
}
