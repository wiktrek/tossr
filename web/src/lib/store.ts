import { useSyncExternalStore } from 'react';
import type { ActivityUnit, Perm, SSOButton, Status, User } from './types';

// Server status (signed-in user and server-wide settings), shared by the whole app.
interface AppState {
  appName: string;
  user: User | null;
  setupNeeded: boolean;
  signup: boolean;
  baseURL: string;
  chunkSize: number;
  parallelUploads: number;
  version: string;
  activityKeep: { n: number; unit: ActivityUnit };
  sso: SSOButton[];
  passwordLogin: boolean;
}

let state: AppState = {
  appName: document.title || 'tossr', user: null, setupNeeded: false, signup: false, baseURL: '', chunkSize: 8 << 20, parallelUploads: 3, version: '', activityKeep: { n: 90, unit: 'day' }, sso: [], passwordLogin: true,
};
const listeners = new Set<() => void>();

export const getState = () => state;

export function setState(patch: Partial<AppState>) {
  state = { ...state, ...patch };
  listeners.forEach((l) => l());
}

export function setUser(patch: Partial<User> | null) {
  setState({ user: patch && state.user ? { ...state.user, ...patch } : (patch as User | null) });
}

export function applyStatus(s: Status) {
  setState({
    appName: s.app_name || 'tossr', user: s.user, setupNeeded: s.setup_needed, signup: s.signup, baseURL: s.base_url,
    chunkSize: s.chunk_size, parallelUploads: s.parallel_uploads || 3, version: s.version, activityKeep: { n: s.activity_keep || 90, unit: s.activity_unit || 'day' },
    sso: s.sso || [], passwordLogin: s.password_login ?? true,
  });
}

const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

export function useAppState(): AppState {
  return useSyncExternalStore(subscribe, getState);
}

// permission check for the signed-in user (admins can do everything)
export const can = (p: Perm, u: User | null = state.user) => !!u && (u.is_admin || !!u.perms?.[p]);
export const displayName = (u: Pick<User, 'display_name' | 'username'>) => u.display_name || u.username;
export const baseURL = () => state.baseURL || location.origin;

// set while a public page (drop or upload link) is sending files, to warn before leaving
export const publicUpload = { busy: false };
