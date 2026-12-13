// Tailwind class sets that many pages share. Small one-off styles stay inline in the markup.

export const card = 'rounded-md border border-border bg-surface';
export const pageHead = 'mb-4 flex min-h-8 flex-wrap items-center gap-2';
export const grid2 = 'grid grid-cols-2 gap-x-4 gap-y-3 max-sm:grid-cols-1';
export const notice = 'rounded-md border border-warn px-3.5 py-2.5 text-warn';
export const noticeSmall = 'rounded-md border border-warn px-3 py-2 text-md text-warn';
export const errorBox = 'border-l-2 border-danger py-0.5 pl-2.5 text-danger';
export const pageLoading = 'min-h-[50vh]';

// data tables: header and cell styles are set from the table, per-cell variants below.
// Those table-level rules outrank a cell's own classes, so cells override them with `!`.
export const table = cn_(
  'w-full border-collapse',
  '[&_th]:border-b [&_th]:px-3 [&_th]:py-[7px] [&_th]:text-left [&_th]:text-xs [&_th]:font-medium [&_th]:text-fg-3',
  '[&_td]:h-10 [&_td]:border-b [&_td]:px-3 [&_td]:py-1.5 [&_td]:align-middle [&_tr:last-child_td]:border-b-0',
);
export const clickableRow = 'cursor-pointer hover:bg-surface-2';
export const numCell = 'text-right! whitespace-nowrap text-fg-2';
export const actionsCell = 'w-[1%] text-right whitespace-nowrap';
export const hideSm = 'max-md:hidden';

function cn_(...parts: string[]) { return parts.join(' '); }
