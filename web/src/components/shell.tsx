import { Clock, Folder, Inbox, Link as LinkIcon, LogOut, Monitor, Moon, Settings, Shield, Sun, type LucideIcon } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { api } from '@/lib/api';
import { fmtSize } from '@/lib/format';
import { queryClient } from '@/lib/query';
import { Link, navigate } from '@/lib/router';
import { displayName, setUser, useAppState } from '@/lib/store';
import { cn } from '@/lib/utils';
import { Meter } from './common';
import { Button } from './ui/button';

export async function logout() {
  await api('POST', '/api/logout').catch(() => {});
  setUser(null);
  queryClient.clear();
  navigate('/login');
}

type ThemeMode = 'system' | 'light' | 'dark';
export const THEMES: [ThemeMode, LucideIcon, string][] = [['system', Monitor, 'System'], ['light', Sun, 'Light'], ['dark', Moon, 'Dark']];
const themeMode = (): ThemeMode => window.tossrTheme?.get() ?? 'system';

export function useTheme(): [ThemeMode, (m: ThemeMode) => void] {
  const [mode, setMode] = useState(themeMode);
  return [mode, (m) => { window.tossrTheme?.set(m); setMode(m); }];
}

function ThemeButton() {
  const [mode, setMode] = useTheme();
  const i = Math.max(0, THEMES.findIndex(([m]) => m === mode));
  const [, Ic, label] = THEMES[i];
  return (
    <Button variant="ghost" size="icon-sm" title={`Theme: ${label}`} onClick={() => setMode(THEMES[(i + 1) % THEMES.length][0])}>
      <Ic />
    </Button>
  );
}

function NavItem({ href, icon: Ic, label, active }: { href: string; icon: LucideIcon; label: string; active: boolean }) {
  return (
    <Link
      href={href}
      className={cn(
        'flex items-center gap-2.5 rounded-sm px-2 py-1.5 hover:no-underline',
        active ? 'bg-select font-medium text-fg' : 'text-fg-2 hover:bg-surface-2 hover:text-fg',
      )}
    >
      <Ic /><span className="max-lg:hidden">{label}</span>
    </Link>
  );
}

export function Shell({ path, children }: { path: string; children: ReactNode }) {
  const { user, appName } = useAppState();
  if (!user) return null;
  const on = (n: string) => (n === '/' ? path === '/' || path.startsWith('/folder/') : path.startsWith(n));
  const pct = user.quota ? Math.min(100, (user.used / user.quota) * 100) : 0;
  return (
    <div className="grid min-h-screen grid-cols-[210px_1fr] max-lg:grid-cols-1 max-lg:grid-rows-[auto_1fr]">
      <aside className={cn(
        'sticky top-0 flex h-screen flex-col gap-px border-r bg-surface px-2.5 py-3.5',
        'max-lg:z-20 max-lg:h-auto max-lg:flex-row max-lg:items-center max-lg:gap-0.5 max-lg:overflow-x-auto max-lg:border-r-0 max-lg:border-b max-lg:py-1.5',
      )}>
        <Link className="flex items-center px-2 pt-0.5 pb-4 text-lg font-[650] text-fg hover:no-underline max-lg:py-0 max-lg:pr-1.5 max-lg:pl-0" href="/">{appName}</Link>
        <nav className="flex flex-col max-lg:flex-row max-lg:gap-0.5">
          <NavItem href="/" icon={Folder} label="Files" active={on('/')} />
          <NavItem href="/drops" icon={Inbox} label="Drops" active={on('/drops')} />
          <NavItem href="/shares" icon={LinkIcon} label="Shared links" active={on('/shares')} />
          <NavItem href="/activity" icon={Clock} label="Activity" active={on('/activity')} />
          {user.is_admin ? <NavItem href="/admin" icon={Shield} label="Administration" active={on('/admin')} /> : null}
          <NavItem href="/settings" icon={Settings} label="Settings" active={on('/settings')} />
        </nav>
        <div className="flex-1" />
        <div className="px-2 py-2.5 text-sm text-fg-2 max-lg:hidden">
          <div className="mb-0.5 text-fg-3">Storage</div>
          {user.quota ? <Meter pct={pct} className="mt-1.5 mb-1" /> : null}
          <div>{user.quota ? `${fmtSize(user.used)} of ${fmtSize(user.quota)}` : `${fmtSize(user.used)} used`}</div>
        </div>
        <div className="mt-1 flex items-center gap-1 border-t pt-2.5 pl-2 max-lg:m-0 max-lg:border-t-0 max-lg:p-0">
          <div className="min-w-0 flex-1 leading-[1.3] max-lg:hidden">
            <div className="truncate">{displayName(user)}</div>
            <div className="text-sm text-fg-3">{user.is_admin ? 'Admin' : 'Member'}</div>
          </div>
          <ThemeButton />
          <Button variant="ghost" size="icon-sm" title="Log out" onClick={logout}><LogOut /></Button>
        </div>
      </aside>
      <main className="w-full max-w-[1180px] min-w-0 px-8 pt-[22px] pb-20 max-lg:px-4 max-lg:pt-4">{children}</main>
    </div>
  );
}
