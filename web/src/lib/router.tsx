import { useEffect, useState, useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent } from 'react';

// Minimal history-API router: the server answers every unknown path with index.html.

const listeners = new Set<() => void>();
const notify = () => listeners.forEach((l) => l());
window.addEventListener('popstate', notify);

export function navigate(path: string, replace = false) {
  if (replace) history.replaceState({}, '', path); else history.pushState({}, '', path);
  window.scrollTo(0, 0);
  notify();
}

// Reads a one-time query parameter (such as an error after a redirect) and removes it from the address bar.
export function takeParam(name: string): string {
  const u = new URL(location.href);
  const v = u.searchParams.get(name) || '';
  if (v) { u.searchParams.delete(name); history.replaceState(history.state, '', u.pathname + u.search + u.hash); }
  return v;
}

// The value of a one-time query parameter when the page opened; it's removed from
// the address bar after the first render, so a reload doesn't repeat it.
export function useParamOnce(name: string): string {
  const [value] = useState(() => new URL(location.href).searchParams.get(name) || '');
  useEffect(() => { if (value) takeParam(name); }, [name, value]);
  return value;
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
