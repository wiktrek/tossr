import type { ComponentProps } from 'react';
import { cn } from '@/lib/utils';

// Without tailwind-merge, extra classes passed in must not fight the ones chosen here:
// pick colour and size through the options, and only add margins, alignment and the like.

const VARIANTS = {
  default: 'border-border-strong bg-surface hover:bg-surface-2',
  primary: 'border-primary bg-primary text-primary-fg hover:border-primary-hover hover:bg-primary-hover',
  danger: 'border-border-strong bg-surface text-danger hover:bg-surface-2',
  'danger-solid': 'border-danger bg-danger text-white',
  ghost: 'border-transparent bg-transparent hover:bg-surface-2',
  // the chosen row in a list of ghost buttons
  picked: 'border-transparent bg-select text-fg shadow-[inset_2px_0_0_var(--accent)]',
};

const SIZES = {
  md: 'h-8 px-3',
  sm: 'h-[26px] px-2 text-md',
  lg: 'h-[38px] px-4',
  icon: 'size-8 p-0',
  'icon-sm': 'size-[26px] p-0 text-md',
};

export type ButtonVariant = keyof typeof VARIANTS;
export type ButtonSize = keyof typeof SIZES;
export interface ButtonStyle { variant?: ButtonVariant; size?: ButtonSize; block?: boolean; className?: string }

// action buttons in table rows and grid tiles: shown on hover, focus, or while their menu is open
export const REVEAL = 'invisible focus-visible:visible data-[state=open]:visible [tr:hover_&]:visible group-hover/tile:visible [@media(hover:none)]:visible';

export function buttonVariants({ variant = 'default', size = 'md', block = false, className }: ButtonStyle = {}) {
  return cn(
    'inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-sm border font-medium whitespace-nowrap hover:no-underline',
    'disabled:cursor-default disabled:opacity-50',
    VARIANTS[variant], SIZES[size], block && 'w-full', className,
  );
}

export function Button({ variant, size, block, className, ...props }: ComponentProps<'button'> & ButtonStyle) {
  return <button className={buttonVariants({ variant, size, block, className })} {...props} />;
}
