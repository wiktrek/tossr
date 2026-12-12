import { Clock, Folder, Inbox, Link as LinkIcon, LogOut, Monitor, Moon, Settings, Shield, Sun, type LucideIcon } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { api } from '@/lib/api';
import { fmtSize } from '@/lib/format';
import { queryClient } from '@/lib/query';
import { Link, navigate } from '@/lib/router';
import { displayName, setUser, useAppState } from '@/lib/store';
import { cn } from '@/lib/utils';

export async function logout() {
  await api('POST', '/api/logout').catch(() => {});
  setUser(null);
  queryClient.clear();
  navigate('/login');
}

type ThemeMode = 'system' | 'light' | 'dark';
export const THEMES: [ThemeMode, LucideIcon, string][] = [['system', Monitor, 'System'], ['light', Sun, 'Light'], ['dark', Moon, 'Dark']];
export const themeMode = (): ThemeMode => window.tossrTheme?.get() ?? 'system';

export function useTheme(): [ThemeMode, (m: ThemeMode) => void] {
  const [mode, setMode] = useState(themeMode);
  return [mode, (m) => { window.tossrTheme?.set(m); setMode(m); }];
}

function ThemeButton() {
  const [mode, setMode] = useTheme();
  const i = Math.max(0, THEMES.findIndex(([m]) => m === mode));
  const [, Ic, label] = THEMES[i];
  return (
    <button className="btn ghost icon sm" title={`Theme: ${label}`} onClick={() => setMode(THEMES[(i + 1) % THEMES.length][0])}>
      <Ic />
    </button>
  );
}

function NavItem({ href, icon: Ic, label, active }: { href: string; icon: LucideIcon; label: string; active: boolean }) {
  return <Link href={href} className={cn(active && 'active')}><Ic /><span>{label}</span></Link>;
}

export function Shell({ path, children }: { path: string; children: ReactNode }) {
  const { user, appName } = useAppState();
  if (!user) return null;
  const on = (n: string) => (n === '/' ? path === '/' || path.startsWith('/folder/') : path.startsWith(n));
  const pct = user.quota ? Math.min(100, (user.used / user.quota) * 100) : 0;
  return (
    <div className="shell">
      <aside className="sidebar">
        <Link className="brand" href="/">{appName}</Link>
        <nav className="nav">
          <NavItem href="/" icon={Folder} label="Files" active={on('/')} />
          <NavItem href="/drops" icon={Inbox} label="Drops" active={on('/drops')} />
          <NavItem href="/shares" icon={LinkIcon} label="Shared links" active={on('/shares')} />
          <NavItem href="/activity" icon={Clock} label="Activity" active={on('/activity')} />
          {user.is_admin ? <NavItem href="/admin" icon={Shield} label="Administration" active={on('/admin')} /> : null}
          <NavItem href="/settings" icon={Settings} label="Settings" active={on('/settings')} />
        </nav>
        <div className="spacer" />
        <div className="usage">
          <div className="k">Storage</div>
          {user.quota ? <div className={cn('meter', pct > 95 ? 'danger' : pct > 80 && 'warn')}><div style={{ width: `${pct}%` }} /></div> : null}
          <div>{user.quota ? `${fmtSize(user.used)} of ${fmtSize(user.quota)}` : `${fmtSize(user.used)} used`}</div>
        </div>
        <div className="userbox">
          <div className="grow who">
            <div className="ellipsis">{displayName(user)}</div>
            <div className="small faint">{user.is_admin ? 'Admin' : 'Member'}</div>
          </div>
          <ThemeButton />
          <button className="btn ghost icon sm" title="Log out" onClick={logout}><LogOut /></button>
        </div>
      </aside>
      <main className="main">{children}</main>
    </div>
  );
}
