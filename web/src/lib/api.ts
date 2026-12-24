import { navigate } from './router';
import { getState, setUser } from './store';

export class ApiError extends Error {
  status: number;
  data: Record<string, any>;
  constructor(msg: string, status: number, data?: Record<string, any> | null) {
    super(msg);
    this.status = status;
    this.data = data || {};
  }
}

export async function api<T = any>(method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<T> {
  const opts: RequestInit & { headers: Record<string, string> } = { method, headers: { 'X-Tossr': '1', ...headers }, credentials: 'same-origin' };
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  let res: Response;
  try {
    res = await fetch(path, opts);
  } catch {
    throw new ApiError('Can’t reach the server', 0);
  }
  let data: any = null;
  try { data = await res.json(); } catch { /* empty */ }
  if (!res.ok) {
    const signedIn = !!getState().user;
    if (res.status === 401 && path.startsWith('/api/') && !path.startsWith('/api/p/') && path !== '/api/login' && path !== '/api/me/verify' && signedIn) {
      setUser(null);
      navigate('/login');
    }
    if (res.status === 403 && data?.must_change_password && signedIn) {
      setUser({ must_change_password: true });
      navigate('/change-password', true);
    }
    throw new ApiError(data?.error || `Request failed (${res.status})`, res.status, data);
  }
  return data as T;
}

export const errorMessage = (e: unknown) => (e instanceof Error ? e.message : String(e));
