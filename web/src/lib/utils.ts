import { clsx, type ClassValue } from 'clsx';

// shadcn's cn() without tailwind-merge: our components never pass conflicting
// utility classes, and tailwind-merge would add ~8 KB gzipped to every page.
export function cn(...inputs: ClassValue[]) {
  return clsx(inputs);
}
