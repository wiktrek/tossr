import * as DialogPrimitive from '@radix-ui/react-dialog';
import { XIcon } from 'lucide-react';
import type { ComponentProps } from 'react';
import { cn } from '@/lib/utils';
import { buttonVariants } from './button';

function Dialog(props: ComponentProps<typeof DialogPrimitive.Root>) {
  return <DialogPrimitive.Root data-slot="dialog" {...props} />;
}

function DialogPortal(props: ComponentProps<typeof DialogPrimitive.Portal>) {
  return <DialogPrimitive.Portal data-slot="dialog-portal" {...props} />;
}

function DialogOverlay({ className, ...props }: ComponentProps<typeof DialogPrimitive.Overlay>) {
  return (
    <DialogPrimitive.Overlay
      data-slot="dialog-overlay"
      className={cn('fixed inset-0 z-50 bg-[rgba(8,8,12,.5)]', className)}
      {...props}
    />
  );
}

const WIDTHS = {
  default: 'w-[min(500px,calc(100vw-32px))]',
  wide: 'w-[min(700px,calc(100vw-32px))]',
  preview: 'w-[min(1100px,calc(100vw-32px))]',
};

function DialogContent({ className, children, size = 'default', showCloseButton = true, ...props }: ComponentProps<typeof DialogPrimitive.Content> & { size?: keyof typeof WIDTHS; showCloseButton?: boolean }) {
  return (
    <DialogPortal>
      <DialogOverlay />
      <DialogPrimitive.Content
        data-slot="dialog-content"
        aria-describedby={undefined}
        className={cn(
          'fixed top-1/2 left-1/2 z-50 flex max-h-[calc(100vh-48px)] -translate-x-1/2 -translate-y-1/2 flex-col',
          'border-border-strong bg-popover text-popover-foreground overflow-auto rounded-lg border shadow-[0_12px_40px_rgba(0,0,0,.25)] outline-none',
          WIDTHS[size],
          className,
        )}
        {...props}
      >
        {children}
        {showCloseButton && (
          <DialogPrimitive.Close className={buttonVariants({ variant: 'ghost', size: 'icon-sm', className: 'absolute top-3 right-3' })} aria-label="Close">
            <XIcon />
          </DialogPrimitive.Close>
        )}
      </DialogPrimitive.Content>
    </DialogPortal>
  );
}

function DialogHeader({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="dialog-header" className={cn('flex items-center gap-2.5 pt-3 pr-12 pb-1 pl-4', className)} {...props} />;
}

function DialogFooter({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="dialog-footer" className={cn('flex justify-end gap-2 border-t px-4 py-2.5', className)} {...props} />;
}

function DialogTitle({ className, ...props }: ComponentProps<typeof DialogPrimitive.Title>) {
  return <DialogPrimitive.Title data-slot="dialog-title" className={cn('min-w-0 flex-1 truncate text-lg font-semibold', className)} {...props} />;
}

export { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle };
