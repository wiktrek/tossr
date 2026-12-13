import { QueryClient, queryOptions, type QueryKey } from '@tanstack/react-query';
import { api, ApiError } from './api';
import { applyStatus } from './store';
import type {
  UpdateInfo,
  AdminUsersResponse, AppPassword, BackupsResponse, Drop, Folder, FolderListing, Identity, RolesResponse, SecurityCheck, Session, Share, SmartFolder, SSOResponse, Status, Submission, TagInfo, TagRule,
} from './types';

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // show cached data instantly when returning to a page, refresh it in the background
      staleTime: 30_000,
      gcTime: 10 * 60_000,
      retry: (count, err) => count < 1 && (!(err instanceof ApiError) || err.status === 0 || err.status >= 500),
    },
  },
});

// GET helper used as the default query function: the key is the URL.
const get = <T,>(url: string) => () => api<T>('GET', url);

// Mark cached data as stale; pages on screen refetch right away.
export function refresh(...keys: QueryKey[]) {
  for (const queryKey of keys) void queryClient.invalidateQueries({ queryKey });
}

// theme.js starts the first status request while the app code is still downloading
async function bootStatus(): Promise<Status | undefined> {
  const early = window.tossrBoot;
  window.tossrBoot = undefined;
  const res = await early?.catch(() => undefined);
  if (!res?.ok) return undefined;
  try { return await res.json(); } catch { return undefined; }
}

export async function loadStatus() {
  applyStatus((await bootStatus()) ?? await api<Status>('GET', '/api/status'));
}

// storage usage shown in the sidebar
export async function refreshUsage() {
  try { await loadStatus(); } catch { /* ignore */ }
}

// Query keys. Kept in one place so mutations can invalidate them.
export const keys = {
  folder: (id: string) => ['folder', id || 'root'] as const,
  search: (q: string, rule: Partial<TagRule> = {}) => ['search', q, rule.all || [], rule.any || [], rule.none || [], rule.kind || ''] as const,
  tags: ['tags'] as const,
  smartFolders: ['smart'] as const,
  smartFolder: (id: string) => ['smart', id] as const,
  tree: ['tree'] as const,
  shares: (q = '') => ['shares', q] as const,
  drops: ['drops'] as const,
  drop: (id: string) => ['drops', id] as const,
  sessions: ['me', 'sessions'] as const,
  appPasswords: ['me', 'app-passwords'] as const,
  identities: ['me', 'identities'] as const,
  adminUsers: ['admin', 'users'] as const,
  adminRoles: ['admin', 'roles'] as const,
  adminVersion: ['admin', 'version'] as const,
  adminSecurity: ['admin', 'security'] as const,
  adminBackups: ['admin', 'backups'] as const,
  adminSSO: ['admin', 'sso'] as const,
  activity: (endpoint: string, kind: string) => ['activity', endpoint, kind] as const,
};

function ruleParams(q: string, rule: Partial<TagRule>) {
  const p = new URLSearchParams();
  if (q) p.set('q', q);
  for (const k of ['all', 'any', 'none'] as const) if (rule[k]?.length) p.set(k, rule[k].join(','));
  if (rule.kind) p.set('kind', rule.kind);
  return p;
}

// Query definitions shared by pages and the hover prefetcher, so both hit the same cache entry.

export const queries = {
  folder: (id: string) => queryOptions({ queryKey: keys.folder(id), queryFn: get<FolderListing>(`/api/folders/${id || 'root'}`) }),
  search: (q: string, rule: Partial<TagRule> = {}) => queryOptions({
    queryKey: keys.search(q, rule),
    queryFn: get<{ folders: Folder[]; files: FolderListing['files'] }>(`/api/search?${ruleParams(q, rule)}`),
  }),
  tags: () => queryOptions({ queryKey: keys.tags, queryFn: get<TagInfo[]>('/api/tags') }),
  smartFolders: () => queryOptions({ queryKey: keys.smartFolders, queryFn: get<SmartFolder[]>('/api/smart-folders') }),
  smartFolder: (id: string) => queryOptions({
    queryKey: keys.smartFolder(id),
    queryFn: get<{ smart: SmartFolder; folders: Folder[]; files: FolderListing['files'] }>(`/api/smart-folders/${id}`),
  }),
  // GitHub is asked at most twice a day by the server; no need to refetch often here
  adminVersion: () => queryOptions({ queryKey: keys.adminVersion, queryFn: get<UpdateInfo>('/api/admin/version'), staleTime: 3_600_000, retry: false }),
  tree: () => queryOptions({ queryKey: keys.tree, queryFn: get<Folder[]>('/api/tree') }),
  shares: (q = '') => queryOptions({ queryKey: keys.shares(q), queryFn: get<Share[]>(`/api/shares${q ? `?${q}` : ''}`) }),
  drops: () => queryOptions({ queryKey: keys.drops, queryFn: get<Drop[]>('/api/drops') }),
  drop: (id: string) => queryOptions({ queryKey: keys.drop(id), queryFn: get<{ drop: Drop; submissions: Submission[] }>(`/api/drops/${id}`) }),
  sessions: () => queryOptions({ queryKey: keys.sessions, queryFn: get<Session[]>('/api/me/sessions') }),
  appPasswords: () => queryOptions({ queryKey: keys.appPasswords, queryFn: get<AppPassword[]>('/api/me/app-passwords') }),
  identities: () => queryOptions({ queryKey: keys.identities, queryFn: get<Identity[]>('/api/me/identities') }),
  adminUsers: () => queryOptions({ queryKey: keys.adminUsers, queryFn: get<AdminUsersResponse>('/api/admin/users') }),
  adminRoles: () => queryOptions({ queryKey: keys.adminRoles, queryFn: get<RolesResponse>('/api/admin/roles') }),
  adminBackups: () => queryOptions({ queryKey: keys.adminBackups, queryFn: get<BackupsResponse>('/api/admin/backups') }),
  adminSSO: () => queryOptions({ queryKey: keys.adminSSO, queryFn: get<SSOResponse>('/api/admin/sso') }),
  adminSecurity: () => queryOptions({ queryKey: keys.adminSecurity, queryFn: () => api<SecurityCheck[]>('GET', '/api/admin/security').catch(() => [] as SecurityCheck[]) }),
};
