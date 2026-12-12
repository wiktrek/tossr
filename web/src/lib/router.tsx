import { useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent } from 'react';

// Minimal history-API router: the server answers every unknown path with index.html.

const listeners = new Set<() => void>();
const notify = () => listeners.forEach((l) => l());
window.addEventListener('popstate', notify);

export function navigate(path: string, replace = false) {
  if (replace) history.replaceState({}, '', path); else history.pushState({}, '', path);
  window.scrollTo(0, 0);
  notify();
}

export function usePath(): string {
  return useSyncExternalStore((l) => { listeners.add(l); return () => { listeners.delete(l); }; }, () => location.pathname);
}

// Called on hover/focus of a link, so the page's code and data are ready on click.
type Prefetcher = (path: string) => void;
let prefetcher: Prefetcher = () => {};
export const setPrefetcher = (fn: Prefetcher) => { prefetcher = fn; };
export const prefetch = (path: string) => prefetcher(path);

type LinkProps = AnchorHTMLAttributes<HTMLAnchorElement> & { href: string };

export function Link({ href, onClick, ...rest }: LinkProps) {
  const go = (e: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(e);
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
    e.preventDefault();
    navigate(href);
  };
  return <a href={href} onClick={go} onMouseEnter={() => prefetch(href)} onFocus={() => prefetch(href)} {...rest} />;
}
