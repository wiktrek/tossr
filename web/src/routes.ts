import type { QueryClient } from '@tanstack/react-query';
import { queries } from './lib/query';
import { can, getState } from './lib/store';

// Page modules are split into their own chunks; `load` is also used to preload them.
export const loaders = {
  auth: () => import('./pages/auth'),
  files: () => import('./pages/files'),
  smart: () => import('./pages/files'),
  drops: () => import('./pages/drops'),
  incoming: () => import('./pages/access'),
  devices: () => import('./pages/devices'),
  send: () => import('./pages/send'),
  shares: () => import('./pages/shares'),
  activity: () => import('./pages/activity'),
  settings: () => import('./pages/settings'),
  admin: () => import('./pages/admin'),
  publicDrop: () => import('./pages/public-drop'),
  publicShare: () => import('./pages/public-share'),
};

type PageKey = keyof typeof loaders;
type RouteKind = 'public' | 'auth' | 'pending' | 'app' | 'admin';

interface RouteDef {
  re: RegExp;
  kind: RouteKind;
  page: PageKey;
  // data the page needs first, fetched ahead of time on hover
  data?: (m: RegExpMatchArray, qc: QueryClient) => void;
}

const routes: RouteDef[] = [
  { re: /^\/receipt\/([^/]+)$/, kind: "public", page: "publicDrop" },
  { re: /^\/devices$/, kind: "app", page: "devices" },
  { re: /^\/receive$/, kind: "public", page: "devices" },
  { re: /^\/send$/, kind: "app", page: "send" },
  { re: /^\/d\/([^/]+)\/?$/, kind: 'public', page: 'publicDrop' },
  { re: /^\/s\/([^/]+)\/?$/, kind: 'public', page: 'publicShare' },
  { re: /^\/(login|signup|setup)$/, kind: 'auth', page: 'auth' },
  { re: /^\/change-password$/, kind: 'pending', page: 'auth' },
  { re: /^\/$/, kind: 'app', page: 'files', data: (_m, qc) => qc.prefetchQuery(queries.folder('')) },
  { re: /^\/folder\/([^/]+)$/, kind: 'app', page: 'files', data: (m, qc) => qc.prefetchQuery(queries.folder(m[1])) },
  { re: /^\/smart\/([^/]+)$/, kind: 'app', page: 'smart', data: (m, qc) => qc.prefetchQuery(queries.smartFolder(m[1])) },
  { re: /^\/drops$/, kind: 'app', page: 'drops', data: (_m, qc) => qc.prefetchQuery(queries.drops()) },
  { re: /^\/drops\/([^/]+)$/, kind: 'app', page: 'drops', data: (m, qc) => qc.prefetchQuery(queries.drop(m[1])) },
  { re: /^\/incoming$/, kind: 'app', page: 'incoming' },
  { re: /^\/shares$/, kind: 'app', page: 'shares', data: (_m, qc) => qc.prefetchQuery(queries.shares()) },
  { re: /^\/activity$/, kind: 'app', page: 'activity' },
  {
    re: /^\/settings$/, kind: 'app', page: 'settings',
    data: (_m, qc) => { void qc.prefetchQuery(queries.sessions()); if (can('webdav')) void qc.prefetchQuery(queries.appPasswords()); },
  },
  {
    re: /^\/admin(?:\/(settings|sso|activity|roles|security|teams|public-links|backups))?$/, kind: 'admin', page: 'admin',
    data: (_m, qc) => { void qc.prefetchQuery(queries.adminUsers()); void qc.prefetchQuery(queries.adminRoles()); void qc.prefetchQuery(queries.adminSecurity()); },
  },
];

export function matchRoute(path: string): [RouteDef, RegExpMatchArray] | null {
  for (const r of routes) {
    const m = path.match(r.re);
    if (m) return [r, m];
  }
  return null;
}

// hover/focus prefetch: page code always, page data only when signed in
export function prefetchPath(path: string, qc: QueryClient) {
  const hit = matchRoute(path);
  if (!hit) return;
  const [r, m] = hit;
  void loaders[r.page]().catch(() => {});
  if (r.data && getState().user && (r.kind !== 'admin' || getState().user?.is_admin)) r.data(m, qc);
}

// after sign-in, fetch the remaining page chunks while the browser is idle
export function preloadAppPages() {
  const idle = window.requestIdleCallback || ((cb: () => void) => setTimeout(cb, 1500));
  idle(() => {
    const keys: PageKey[] = ['files', 'drops', 'shares', 'activity', 'settings'];
    if (getState().user?.is_admin) keys.push('admin');
    for (const k of keys) void loaders[k]().catch(() => {});
  });
}
