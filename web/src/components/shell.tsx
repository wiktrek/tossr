import { tr } from '@/lib/language';
import { Commands } from './commands';
import { useQuery } from '@tanstack/react-query';
import { Users, ArrowUpCircle, ChevronsUpDown, Clock, Folder, FolderSearch, Inbox, Link as LinkIcon, LogOut, Monitor, Moon, Settings, Shield, Sun, type LucideIcon } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { api } from '@/lib/api';
import { fmtSize } from '@/lib/format';
import { queries, queryClient } from '@/lib/query';
import { Link, navigate } from '@/lib/router';
import { can, displayName, setUser, useAppState } from '@/lib/store';
import { cn } from '@/lib/utils';
import { Meter } from './common';
import { MenuButton } from './menu';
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
      title={tr(label)}
      className={cn(
        'flex items-center gap-2.5 rounded-sm px-2 py-1.5 hover:no-underline',
        active ? 'bg-select font-medium text-fg' : 'text-fg-2 hover:bg-surface-2 hover:text-fg',
      )}
    >
      <Ic className="flex-none" /><span className="truncate max-lg:hidden">{tr(label)}</span>
    </Link>
  );
}

// saved tag rules, listed under the main links
function SmartFolders({ path }: { path: string }) {
  const { data } = useQuery(queries.smartFolders());
  if (!data?.length) return null;
  return (
    <>
      <div className="mt-4 mb-1 px-2 text-xs font-medium text-fg-3 max-lg:hidden">Smart folders</div>
      {data.map((s) => (
        <NavItem key={s.id} href={`/smart/${s.id}`} icon={FolderSearch} label={s.name} active={path === `/smart/${s.id}`} />
      ))}
    </>
  );
}

// account pages and sign-out, behind the user's name
function UserMenu({ path }: { path: string }) {
  const { user } = useAppState();
  const update = useQuery({ ...queries.adminVersion(), enabled: !!user?.is_admin });
  if (!user) return null;
  const outdated = !!user.is_admin && !!update.data?.outdated;
  const here = ['/settings', '/activity', '/admin'].some((p) => path.startsWith(p));
  return (
    <MenuButton
      side="top" align="start"
      items={() => [
        { icon: Settings, label: 'Settings', action: () => navigate('/settings') },
        { icon: Clock, label: 'Activity', action: () => navigate('/activity') },
        user.is_admin && { icon: Shield, label: 'Administration', action: () => navigate('/admin') },
        outdated && { icon: ArrowUpCircle, label: `Update to ${update.data!.latest}`, action: () => window.open(update.data!.url, '_blank', 'noopener') },
        '-',
        { icon: LogOut, label: 'Log out', action: logout },
      ]}
      trigger={
        <button
          title={displayName(user)}
          className={cn(
            'flex min-w-0 flex-1 items-center gap-2 rounded-sm px-2 py-1 text-left leading-[1.3] hover:bg-surface-2 max-lg:flex-none max-lg:p-1.5',
            here && 'bg-select',
          )}
        >
          <span className="relative max-lg:block lg:hidden"><Settings className="size-4" />{outdated ? <Dot /> : null}</span>
          <span className="min-w-0 flex-1 max-lg:hidden">
            <span className="block truncate">{displayName(user)}</span>
            <span className="flex items-center gap-1.5 text-sm text-fg-3">
              {user.is_admin ? 'Admin' : 'Member'}
              {outdated ? <span className="text-warn">· update available</span> : null}
            </span>
          </span>
          <ChevronsUpDown className="size-3.5 flex-none text-fg-3 max-lg:hidden" />
        </button>
      }
    />
  );
}

const Dot = () => <span className="absolute -top-0.5 -right-0.5 size-2 rounded-full bg-warn" />;

function SecurityAlerts({ admin, userId }: { admin: boolean; userId: string }) {
  const alerts = useQuery({
    queryKey: ['alerts', admin, userId],
    queryFn: () => api<{ name: string; kind: string; count: number }[]>('GET', '/api/alerts'),
    refetchInterval: 30000,
  });
  if (!alerts.data?.length) return null;
  return <div role="alert" className="mb-4 rounded-sm border border-warn p-3 text-sm">
    <Link href={admin ? '/admin/activity' : '/activity'} className="font-medium">Security alert · Review activity</Link>
    {alerts.data.map((a,i) => <p key={i}>{a.name} · {a.count} {a.kind === 'share_denied' ? 'denied share requests' : a.kind === 'share_password_failed' ? 'incorrect link passwords' : 'failed sign-ins'} in the last 10 minutes</p>)}
  </div>;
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
        <Commands key={user.id} user={user} />
        <nav className="flex flex-col max-lg:flex-row max-lg:gap-0.5">
          <NavItem href="/" icon={Folder} label="Files" active={on('/')} />
          <NavItem href="/drops" icon={Inbox} label="Drops" active={on('/drops')} />
          {can("upload") && can("share") && can("delete") && <NavItem href="/send" icon={ArrowUpCircle} label="Quick Send" active={on("/send")} />}
          <NavItem href="/devices" icon={Monitor} label="Devices" active={on("/devices")} />
          <NavItem href="/shares" icon={LinkIcon} label="Shared links" active={on('/shares')} />
          <NavItem href="/incoming" icon={Users} label="Shared with me" active={on('/incoming')} />
          <SmartFolders path={path} />
        </nav>
        <div className="flex-1" />
        <div className="px-2 py-2.5 text-sm text-fg-2 max-lg:hidden">
          <div className="mb-0.5 text-fg-3">{tr('Storage')}</div>
          {user.quota ? <Meter pct={pct} className="mt-1.5 mb-1" /> : null}
          <div>{user.quota ? `${fmtSize(user.used)} of ${fmtSize(user.quota)}` : `${fmtSize(user.used)} used`}</div>
        </div>
        <div className="mt-1 flex items-center gap-1 border-t pt-2.5 max-lg:m-0 max-lg:border-t-0 max-lg:p-0">
          <UserMenu path={path} />
          <ThemeButton />
        </div>
      </aside>
      <main className="w-full max-w-[1180px] min-w-0 px-8 pt-[22px] pb-20 max-lg:px-4 max-lg:pt-4"><SecurityAlerts userId={user.id} admin={!!user.is_admin} />{children}</main>
    </div>
  );
}
