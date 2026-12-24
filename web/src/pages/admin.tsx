import { useQuery } from '@tanstack/react-query';
import {
  Ban, Check as CheckI, Clock, DatabaseBackup, KeyRound, Lock, LogIn, Monitor, Pencil, Plus, RefreshCw, Settings, Shield, Trash2, User as UserI, Users,
} from 'lucide-react';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { Badge, Check, copyText, Empty, fail, Field, Meter, RichText, RowIcon, SearchInput, SizeInput, Stat, STATS, Tag, toast, useTitle } from '@/components/common';
import { Button, REVEAL } from '@/components/ui/button';
import { Input, Select } from '@/components/ui/input';
import { MenuButton, type MenuItem } from '@/components/menu';
import { confirmDialog, modal, openDialog, Modal } from '@/components/dialogs';
import { api } from '@/lib/api';
import { EXAMPLES, useExample } from '@/lib/examples';
import { fmtSize, plural, timeAgo } from '@/lib/format';
import { keys, loadStatus, queries, queryClient, refresh } from '@/lib/query';
import { Link } from '@/lib/router';
import { baseURL, displayName, getState, setState } from '@/lib/store';
import type { ActivityUnit, AdminUser, AdminUsersResponse, Perms, Role, RolesResponse, SecurityCheck, ServerSettings, Session, User } from '@/lib/types';
import { actionsCell, card, clickableRow, grid2, hideSm, notice, numCell, pageHead, pageLoading, table } from '@/lib/styles';
import { cn } from '@/lib/utils';
import { Teams } from './teams';
import { PublicInventory } from './access';
import { ActivityView } from './activity';
import { BackupsView } from './admin-backups';
import { SSOView } from './admin-sso';
import { PERM_INFO, permText, Section, SessionRow } from './settings';

const reloadUsers = () => refresh(keys.adminUsers);
const reloadRoles = () => refresh(keys.adminRoles, keys.adminUsers);
const roles = () => queryClient.getQueryData<RolesResponse>(keys.adminRoles) ?? { roles: [], default_role: '' };

function RoleSelect({ value, onChange, admin = false, disabled = false }: { value: string; onChange: (v: string) => void; admin?: boolean; disabled?: boolean }) {
  return (
    <Select value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
      {admin ? <option value="@admin">Administrator</option> : null}
      {roles().roles.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
    </Select>
  );
}

// ---- roles

function RolesView({ data }: { data: RolesResponse }) {
  return (
    <div className="flex flex-col gap-3">
      <p className="text-fg-2">Roles set what accounts can do.</p>
      <div className={card}>
        <table className={table}>
          <thead><tr><th>Role</th><th className={hideSm}>Allows</th><th className={numCell}>Accounts</th><th /></tr></thead>
          <tbody>
            {data.roles.map((r) => (
              <tr key={r.id} className={clickableRow} onClick={() => roleEditor(r)}>
                <td><div className="flex items-center gap-2"><span className="truncate">{r.name}</span>{r.id === data.default_role ? <Tag>default</Tag> : null}</div></td>
                <td className={cn(hideSm, 'text-sm text-fg-2')}>{permText(r.perms)}{r.max_share_days ? `; links up to ${plural(r.max_share_days, 'day')}` : ''}</td>
                <td className={numCell}>{plural(r.users, 'user')}</td>
                <td className={actionsCell} onClick={(e) => e.stopPropagation()}>
                  <MenuButton className={REVEAL} items={() => [
                    { icon: Pencil, label: 'Edit role', action: () => roleEditor(r) },
                    { icon: Plus, label: 'Duplicate', action: () => roleEditor({ ...r, id: '', name: `${r.name} copy` }) },
                    '-',
                    r.id === data.default_role ? null : { icon: Trash2, label: 'Delete role', danger: true, action: () => deleteRoleDialog(r) },
                  ]} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

const NEW_ROLE: Omit<Role, 'id' | 'users'> = {
  name: '', perms: { upload: true, organize: true, delete: true, share: true, share_upload: false, drops: true, webhooks: false, webdav: false }, max_share_days: 0,
};

function RoleEditor({ role, close }: { role: Partial<Role> | null; close: () => void }) {
  const exRole = useExample(EXAMPLES.role);
  const r = { ...NEW_ROLE, ...role };
  const isNew = !r.id;
  const [name, setName] = useState(r.name);
  const [perms, setPerms] = useState<Perms>({ ...r.perms });
  const [days, setDays] = useState(r.max_share_days ? String(r.max_share_days) : '');
  const groups = [...new Set(PERM_INFO.map((p) => p[3]))];
  return (
    <Modal
      title={isNew ? 'New role' : `Edit ${r.name}`} close={close}
      actions={[{ label: 'Cancel' }, {
        label: isNew ? 'Create role' : 'Save', primary: true, submit: true,
        onClick: async () => {
          const payload = { name: name.trim(), max_share_days: +days || 0, perms: Object.fromEntries(PERM_INFO.map(([k]) => [k, !!perms[k]])) };
          if (isNew) await api('POST', '/api/admin/roles', payload); else await api('PUT', `/api/admin/roles/${r.id}`, payload);
          toast(isNew ? 'Role created' : 'Role saved');
          reloadRoles();
        },
      }]}
    >
      <Field label="Name"><Input value={name} required maxLength={40} placeholder={`e.g. ${exRole}`} onChange={(e) => setName(e.target.value)} /></Field>
      <div className="grid grid-cols-2 gap-x-6 gap-y-[18px] max-sm:grid-cols-1">
        {groups.map((g) => (
          <div key={g} className="flex flex-col gap-1.5">
            <div className="mt-1 text-md font-semibold text-fg-2">{g}</div>
            {PERM_INFO.filter((p) => p[3] === g).map(([k, label]) => (
              <Check key={k} label={label} checked={!!perms[k]} onChange={(v) => setPerms({ ...perms, [k]: v })} />
            ))}
            {g === 'Sharing' ? (
              <Field label="Longest link lifetime (days)" className="mt-1 max-w-[220px]">
                <Input type="number" min="0" max="3650" placeholder="No limit" value={days} onChange={(e) => setDays(e.target.value)} />
              </Field>
            ) : null}
          </div>
        ))}
      </div>
    </Modal>
  );
}

const roleEditor = (r: Partial<Role> | null) => openDialog((close) => <RoleEditor role={r} close={close} />);

function DeleteRole({ role, close }: { role: Role; close: () => void }) {
  const { roles: all, default_role } = roles();
  const others = all.filter((x) => x.id !== role.id);
  const [moveTo, setMoveTo] = useState(others.some((x) => x.id === default_role) ? default_role : others[0]?.id || '');
  return (
    <Modal
      title={`Delete ${role.name}?`} close={close}
      actions={[{ label: 'Cancel' }, {
        label: 'Delete role', danger: true,
        onClick: async () => { await api('DELETE', `/api/admin/roles/${role.id}?move_to=${encodeURIComponent(moveTo)}`); toast('Role deleted'); reloadRoles(); },
      }]}
    >
      {role.users ? (
        <>
          <p className="text-fg-2">{`${plural(role.users, 'account')} ${role.users === 1 ? 'has' : 'have'} this role.`}</p>
          <Field label="Move them to">
            <Select value={moveTo} onChange={(e) => setMoveTo(e.target.value)}>
              {others.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
            </Select>
          </Field>
        </>
      ) : <p className="text-fg-2">No accounts use this role.</p>}
    </Modal>
  );
}

const deleteRoleDialog = (r: Role) => openDialog((close) => <DeleteRole role={r} close={close} />);

// ---- security

function SecurityView({ checks }: { checks: SecurityCheck[] }) {
  if (!checks.length) {
    return <div className={card}><Empty title="No problems found" /></div>;
  }
  const order = { warn: 0, info: 1 };
  return (
    <div className="flex flex-col gap-2.5">
      {[...checks].sort((a, b) => order[a.level] - order[b.level]).map((c, i) => (
        <div key={i} className={cn(card, 'px-4 py-3.5')}>
          <div className="flex items-start gap-2">
            {c.level === 'warn' ? <RowIcon icon={Shield} className="text-warn" /> : <RowIcon icon={CheckI} />}
            <div className="min-w-0 flex-1"><div className="mb-0.5 font-[550]">{c.title}</div><p className="text-sm text-fg-2"><RichText text={c.detail} /></p></div>
          </div>
        </div>
      ))}
    </div>
  );
}

// ---- users

function credentialsDialog(title: string, username: string, password: string) {
  const text = `URL: ${baseURL()}\nUsername: ${username}\nTemporary password: ${password}`;
  modal({
    title,
    children: <><p className="text-fg-2">Shown only once.</p><div className="rounded-md border bg-surface-2 p-4 font-mono text-sm whitespace-pre-wrap">{text}</div></>,
    actions: [{ label: 'Done' }, { label: 'Copy', primary: true, onClick: () => { void copyText(text, 'Credentials'); return false; } }],
  });
}

function UsersView({ data }: { data: AdminUsersResponse }) {
  const me = getState().user!.id;
  const [filter, setFilter] = useState('');
  const active = data.users.filter((u) => !u.disabled).length;
  const st = data.storage || {};
  const where = [st.path, st.network && st.fs ? st.fs.toUpperCase() + ' share' : null].filter(Boolean).join(' · ');
  const q = filter.trim().toLowerCase();
  const list = data.users.filter((u) => !q || [u.username, u.display_name, u.email].some((x) => (x || '').toLowerCase().includes(q)));
  const stat = (k: string, v: ReactNode) => <Stat label={k}>{v}</Stat>;
  return (
    <div className="flex flex-col gap-4">
      {st.available === false ? (
        <div className={notice}><b>File storage is unavailable. </b>{`Uploads and downloads are paused until ${st.path} is reachable again. If it is a network share, check that it is mounted.`}</div>
      ) : null}
      <div className={cn(card, STATS)}>
        {stat('Active users', <>{active}{active !== data.users.length ? <small>{` of ${data.users.length}`}</small> : null}</>)}
        {stat('Stored', fmtSize(data.total_used))}
        {st.total ? stat('Free on storage', <>{fmtSize(st.free)}<small>{` of ${fmtSize(st.total)}`}</small></>) : null}
        <div className="min-w-[200px] flex-1"><div className="text-xs text-fg-3">Files stored in</div><div className="mt-[3px] truncate font-mono text-sm" title={where}>{where}</div></div>
      </div>
      <div className="flex items-center gap-2">
        <SearchInput className="w-[280px]" placeholder="Filter users" value={filter} onChange={setFilter} />
      </div>
      <div className={card}>
        <table className={table}>
          <thead><tr><th>User</th><th className={hideSm}>Role</th><th className={hideSm}>Storage</th><th className={hideSm}>Last login</th><th /></tr></thead>
          <tbody>
            {list.map((u) => <UserRow key={u.id} u={u} me={me} settings={data.settings} />)}
            {!list.length ? <tr><td colSpan={5}><Empty className="p-6">No users match.</Empty></td></tr> : null}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function UserRow({ u, me, settings }: { u: AdminUser; me: string; settings: ServerSettings }) {
  const pct = u.quota ? Math.min(100, (u.used / u.quota) * 100) : 0;
  return (
    <tr className={cn(u.disabled && '[&>td]:opacity-55')}>
      <td>
        <div className="flex min-w-0 items-center gap-2.5">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="truncate">{displayName(u)}</span>
              {u.id === me ? <span className="text-sm text-fg-3">(you)</span> : null}
              {u.disabled ? <Badge tone="danger">Disabled</Badge> : null}
              {u.must_change_password ? <Badge tone="warn">Must change password</Badge> : null}
              {u.totp_enabled ? <Tag title="Two-factor sign-in is on">2FA</Tag> : null}
              {u.has_password === false ? <Tag title="Signs in only with single sign-on">SSO</Tag> : null}
            </div>
            <div className="truncate text-sm text-fg-3">{`@${u.username}${u.email ? ' · ' + u.email : ''}`}</div>
          </div>
        </div>
      </td>
      <td className={cn(hideSm, 'text-sm')} title={permText(u.perms, u.is_admin)}>{u.is_admin ? 'Administrator' : u.role || <span className="text-fg-3">no role</span>}</td>
      <td className={cn(hideSm, 'min-w-[150px]')}>
        <div className="text-sm">{fmtSize(u.used)}<span className="text-fg-3">{u.quota ? ` / ${fmtSize(u.quota)}` : ' · unlimited'}</span></div>
        {u.quota ? <Meter pct={pct} className="mt-1" /> : null}
      </td>
      <td className={cn(hideSm, 'text-sm text-fg-2')}>
        {u.last_login_at ? timeAgo(u.last_login_at) : 'never'}
        {u.sessions ? <div className="text-fg-3">{`${u.sessions} device${u.sessions > 1 ? 's' : ''}`}</div> : null}
      </td>
      <td className={actionsCell}><MenuButton className={REVEAL} items={() => userMenu(u, me, settings)} /></td>
    </tr>
  );
}

function userMenu(u: AdminUser, me: string, settings: ServerSettings): MenuItem[] {
  const self = u.id === me;
  const patch = async (body: object, msg: string) => {
    try { await api('PATCH', `/api/admin/users/${u.id}`, body); toast(msg); reloadUsers(); } catch (e) { fail(e); }
  };
  return [
    { icon: Pencil, label: 'Edit user', action: () => userEditor(u, settings) },
    !self && {
      icon: KeyRound, label: 'Reset password',
      action: async () => {
        if (!(await confirmDialog(`Reset ${displayName(u)}’s password?`, 'They will be signed out and get a temporary password.', { danger: false, label: 'Reset' }))) return;
        try {
          const r = await api<{ password: string }>('POST', `/api/admin/users/${u.id}/reset-password`);
          credentialsDialog('Temporary password', u.username, r.password); reloadUsers();
        } catch (e) { fail(e); }
      },
    },
    !self && !u.must_change_password && u.has_password && { icon: RefreshCw, label: 'Require password change', action: () => patch({ must_change_password: true }, 'They’ll have to change it at next login') },
    { icon: Monitor, label: 'Devices & sessions', action: () => sessionsDialog(u) },
    u.totp_enabled && !self && {
      icon: Lock, label: 'Turn off two-factor',
      action: async () => {
        if (!(await confirmDialog(`Turn off two-factor sign-in for ${displayName(u)}?`, 'Use this when they lost their phone and recovery codes. They can set it up again in Settings.', { label: 'Turn off' }))) return;
        try { await api('POST', `/api/admin/users/${u.id}/totp-reset`); toast('Two-factor sign-in turned off'); reloadUsers(); } catch (e) { fail(e); }
      },
    },
    { icon: Clock, label: 'Activity', action: () => modal({ title: `Activity: ${displayName(u)}`, size: 'wide', children: <ActivityView endpoint={`/api/admin/activity?user=${encodeURIComponent(u.id)}`} admin /> }) },
    '-',
    self ? null : u.is_admin
      ? { icon: UserI, label: 'Make member', action: () => patch({ is_admin: false }, `${u.username} is now a member`) }
      : { icon: Shield, label: 'Make admin', action: () => patch({ is_admin: true }, `${u.username} is now an admin`) },
    self ? null : u.disabled
      ? { icon: CheckI, label: 'Enable account', action: () => patch({ disabled: false }, 'Account enabled') }
      : {
        icon: Ban, label: 'Disable account',
        action: async () => {
          if (!(await confirmDialog(`Disable ${displayName(u)}?`, 'They can’t log in; their drops and links stop working. Files are kept.', { label: 'Disable' }))) return;
          await patch({ disabled: true }, 'Account disabled');
        },
      },
    !self && { icon: Trash2, label: 'Delete user', danger: true, action: () => openDialog((close) => <DeleteUser u={u} close={close} />) },
  ];
}

function DeleteUser({ u, close }: { u: AdminUser; close: () => void }) {
  const [typed, setTyped] = useState('');
  return (
    <Modal
      title={`Delete ${displayName(u)}?`} close={close}
      actions={[{ label: 'Cancel' }, {
        label: 'Delete user', danger: true, submit: true,
        onClick: async () => {
          if (typed.trim() !== u.username) { toast.error('The username doesn’t match'); return false; }
          await api('DELETE', `/api/admin/users/${u.id}`);
          toast('User deleted'); reloadUsers();
        },
      }]}
    >
      <p className="text-fg-2">{`Permanently deletes ${plural(u.files, 'file')} (${fmtSize(u.used)}), ${plural(u.drops, 'drop')} and ${plural(u.shares, 'link')}.`}</p>
      <Field label={`Type ${u.username} to confirm`}>
        <Input placeholder={u.username} autoComplete="off" data-select="no" value={typed} onChange={(e) => setTyped(e.target.value)} />
      </Field>
    </Modal>
  );
}

async function sessionsDialog(u: AdminUser) {
  let list: Session[];
  try { list = await api<Session[]>('GET', `/api/admin/users/${u.id}/sessions`); } catch (e) { return fail(e); }
  modal({
    title: `Devices: ${displayName(u)}`,
    children: list.length ? <div>{list.map((s) => <SessionRow key={s.id} s={s} />)}</div> : <p className="text-fg-2">Not signed in anywhere.</p>,
    actions: [{ label: 'Close' }, ...(list.some((s) => !s.current) ? [{
      label: 'Sign out everywhere', danger: true,
      onClick: async () => {
        const r = await api<{ revoked: number }>('DELETE', `/api/admin/users/${u.id}/sessions`);
        toast(`Signed out of ${plural(r.revoked, 'session')}`); reloadUsers();
      },
    }] : [])],
  });
}

const randomPassword = () => Array.from({ length: 3 }, () => Math.random().toString(36).slice(2, 6)).join('-');

function UserEditor({ user, settings, close }: { user: AdminUser | null; settings: ServerSettings; close: () => void }) {
  const [exUser, exName] = useExample(EXAMPLES.person);
  const isNew = !user;
  const { default_role } = roles();
  const u: Partial<User> = user || { username: '', display_name: '', email: '', is_admin: false, disabled: false, must_change_password: true, quota: settings.default_quota || 0, role_id: default_role };
  const self = u.id === getState().user?.id;
  const [f, setF] = useState({
    username: u.username || '', display_name: u.display_name || '', email: u.email || '', password: '',
    must_change: !!u.must_change_password, disabled: !!u.disabled, quota: u.quota || 0,
    role: u.is_admin ? '@admin' : u.role_id || default_role,
  });
  const set = <K extends keyof typeof f>(k: K) => (v: (typeof f)[K]) => setF((cur) => ({ ...cur, [k]: v }));
  const isAdmin = f.role === '@admin';
  const role = roles().roles.find((x) => x.id === f.role);
  return (
    <Modal
      title={isNew ? 'Add user' : `Edit ${displayName(user)}`} size="wide" close={close}
      actions={[{ label: 'Cancel' }, {
        label: isNew ? 'Create user' : 'Save changes', primary: true, submit: true,
        onClick: async () => {
          const payload: Record<string, unknown> = {
            username: f.username.trim(), display_name: f.display_name, email: f.email.trim(),
            is_admin: isAdmin, quota: f.quota, must_change_password: f.must_change,
          };
          if (!isAdmin) payload.role_id = f.role;
          if (isNew) {
            if (!f.password) { toast.error('Enter or generate a password'); return false; }
            payload.password = f.password;
            const created = await api<User>('POST', '/api/admin/users', payload);
            toast('User created'); reloadUsers();
            credentialsDialog('User created', created.username, f.password);
          } else {
            if (f.password) payload.password = f.password;
            if (!self) payload.disabled = f.disabled;
            await api('PATCH', `/api/admin/users/${user.id}`, payload);
            toast('Saved'); reloadUsers();
            if (self) await loadStatus();
          }
        },
      }]}
    >
      <div className={grid2}>
        <Field label="Username"><Input value={f.username} autoComplete="off" required placeholder={`e.g. ${exUser}`} onChange={(e) => set('username')(e.target.value)} /></Field>
        <Field label="Display name"><Input value={f.display_name} autoComplete="off" placeholder={`e.g. ${exName}`} onChange={(e) => set('display_name')(e.target.value)} /></Field>
        <Field label="Email"><Input type="email" value={f.email} autoComplete="off" placeholder="Optional" onChange={(e) => set('email')(e.target.value)} /></Field>
        <Field label="Storage quota"><SizeInput value={u.quota} onChange={set('quota')} placeholder="Unlimited" /></Field>
      </div>
      <Field label={isNew ? 'Password' : 'New password'}>
        <div className="flex gap-1.5">
          <Input className="flex-1" type="text" autoComplete="off" placeholder={isNew ? '' : 'Unchanged'} value={f.password} onChange={(e) => set('password')(e.target.value)} />
          <Button type="button" onClick={() => set('password')(randomPassword())}><RefreshCw />Generate</Button>
        </div>
      </Field>
      <Check label="Change at next login" checked={f.must_change} onChange={set('must_change')} />
      <Field label="Role" hint={isAdmin ? 'Full access, including users and settings.' : role ? permText(role.perms) : ''}>
        <RoleSelect value={f.role} onChange={set('role')} admin disabled={self && !!u.is_admin} />
      </Field>
      {isNew || self ? null : <Check label="Account disabled" checked={f.disabled} onChange={set('disabled')} />}
    </Modal>
  );
}

const userEditor = (u: AdminUser | null, settings: ServerSettings) => openDialog((close) => <UserEditor user={u} settings={settings} close={close} />);

// ---- server settings

// longest activity history per unit, about ten years (matches the server)
const ACTIVITY_MAX: Record<ActivityUnit, number> = { day: 3650, month: 120, year: 10 };

function ServerSettingsView({ st }: { st: ServerSettings }) {
  const [f, setF] = useState({
    app_name: st.app_name, signup: st.signup, base_url: st.base_url, default_quota: st.default_quota, max_file_size: st.max_file_size, chunk_size: st.chunk_size,
    require_mfa: st.require_mfa, idle_minutes: st.idle_minutes, parallel_downloads: st.parallel_downloads, upload_hours: st.upload_hours,
    ip_allow: st.ip_allow, ip_block: st.ip_block, country_allow: st.country_allow, country_block: st.country_block,
    parallel_uploads: String(st.parallel_uploads), session_days: String(st.session_days), activity_keep: String(st.activity_keep), activity_unit: st.activity_unit,
    default_role: roles().default_role,
  });
  const set = <K extends keyof typeof f>(k: K) => (v: (typeof f)[K]) => setF((cur) => ({ ...cur, [k]: v }));
  const num = (k: 'parallel_uploads' | 'session_days' | 'activity_keep') => (e: { target: { value: string } }) => set(k)(e.target.value);

  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      const saved = await api<ServerSettings>('PUT', '/api/admin/settings', {
        app_name: f.app_name.trim(), signup: f.signup, base_url: f.base_url.trim(), default_quota: f.default_quota, max_file_size: f.max_file_size,
        require_mfa: f.require_mfa, idle_minutes: f.idle_minutes, parallel_downloads: f.parallel_downloads, upload_hours: f.upload_hours,
        ip_allow: f.ip_allow, ip_block: f.ip_block, country_allow: f.country_allow, country_block: f.country_block,
        chunk_size: f.chunk_size || 8 << 20, parallel_uploads: +f.parallel_uploads || 3, session_days: +f.session_days || 30,
        activity_keep: +f.activity_keep || 90, activity_unit: f.activity_unit, default_role: f.default_role,
      });
      setState({ appName: saved.app_name, signup: saved.signup, baseURL: saved.base_url, chunkSize: saved.chunk_size, parallelUploads: saved.parallel_uploads, activityKeep: { n: saved.activity_keep, unit: saved.activity_unit } });
      reloadRoles();
      toast('Saved');
    } catch (ex) { fail(ex); }
  }

  return (
    <form onSubmit={submit}>
      <Section title="Access policy" desc="Use comma-separated IP addresses or CIDRs. Country codes require a trusted proxy that overwrites X-Tossr-Country. Block rules take priority.">
        <Check label="Require authenticator setup for all users" checked={f.require_mfa} onChange={set('require_mfa')} />
        <div className={grid2}>
          {([['ip_allow','Allowed IPs'],['ip_block','Blocked IPs'],['country_allow','Allowed countries'],['country_block','Blocked countries']] as const).map(([k,label])=><Field key={k} label={label}><Input value={f[k]} onChange={e=>set(k)(e.target.value)} /></Field>)}
        </div>
      </Section>
      <Section title="General" desc="Leave the public URL empty to use the browser’s address.">
        <Field label="App name"><Input value={f.app_name} maxLength={40} placeholder="tossr" onChange={(e) => set('app_name')(e.target.value)} /></Field>
        <Field label="Public URL"><Input value={f.base_url} placeholder={location.origin} onChange={(e) => set('base_url')(e.target.value)} /></Field>
        <div className={grid2}>
          <Field label="Idle timeout in minutes (0 disables)"><Input type="number" min="0" value={f.idle_minutes} onChange={e=>set('idle_minutes')(+e.target.value)} /></Field>
          <Field label="Parallel downloads per IP"><Input type="number" min="1" max="100" value={f.parallel_downloads} onChange={e=>set('parallel_downloads')(+e.target.value)} /></Field>
          <Field label="Discard inactive uploads after (hours)"><Input type="number" min="1" max="2160" value={f.upload_hours} onChange={e=>set('upload_hours')(+e.target.value)} /></Field>
          <Field label="Login lasts (days)"><Input type="number" min="1" max="365" value={f.session_days} onChange={num('session_days')} /></Field>
          <Field label="Keep activity for">
            <div className="flex items-center gap-2">
              <Input type="number" min="1" max={ACTIVITY_MAX[f.activity_unit]} value={f.activity_keep} onChange={num('activity_keep')} />
              <Select auto value={f.activity_unit} onChange={(e) => set('activity_unit')(e.target.value as ActivityUnit)}>
                <option value="day">days</option>
                <option value="month">months</option>
                <option value="year">years</option>
              </Select>
            </div>
          </Field>
        </div>
        <Check label="Allow public sign-up" checked={f.signup} onChange={set('signup')} />
      </Section>
      <Section title="Uploads" desc="Keep the chunk size below your proxy’s upload limit.">
        <div className={grid2}>
          <Field label="Max file size"><SizeInput value={st.max_file_size} onChange={set('max_file_size')} placeholder="Unlimited" /></Field>
          <Field label="Chunk size"><SizeInput value={st.chunk_size} onChange={set('chunk_size')} placeholder="8" /></Field>
          <Field label="Parallel uploads"><Input type="number" min="1" max="10" value={f.parallel_uploads} onChange={num('parallel_uploads')} /></Field>
        </div>
      </Section>
      <Section title="New users" desc="Defaults for new accounts.">
        <div className={grid2}>
          <Field label="Role"><RoleSelect value={f.default_role} onChange={set('default_role')} /></Field>
          <Field label="Default quota"><SizeInput value={st.default_quota} onChange={set('default_quota')} placeholder="Unlimited" /></Field>
        </div>
      </Section>
      <Section><div><Button variant="primary" type="submit">Save settings</Button></div></Section>
    </form>
  );
}

// ---- page

type Tab = 'users' | 'roles' | 'settings' | 'sso' | 'activity' | 'security' | 'teams' | 'public-links' | 'backups';

function TabLink({ tab, current, href, icon: Ic, children }: { tab: Tab; current: Tab; href: string; icon: typeof Users; children: ReactNode }) {
  return (
    <Link
      href={href}
      className={cn(
        '-mb-px flex items-center gap-1.5 border-b-2 px-2.5 py-[7px] hover:text-fg hover:no-underline',
        tab === current ? 'border-fg font-medium text-fg' : 'border-transparent text-fg-2',
      )}
    >
      <Ic />{children}
    </Link>
  );
}

function Count({ warn = false, children }: { warn?: boolean; children: ReactNode }) {
  return <span className={cn('text-xs', warn ? 'text-warn' : 'text-fg-3')}>{children}</span>;
}

// shown when GitHub has a newer release than this server
function UpdateNotice() {
  const { data } = useQuery(queries.adminVersion());
  if (!data?.outdated) return null;
  return (
    <div className={cn(notice, 'mb-4 flex flex-wrap items-center gap-x-3 gap-y-1')}>
      <span className="flex-1">{`tossr ${data.latest} is available. This server runs ${data.current}.`}</span>
      <a href={data.url} target="_blank" rel="noopener noreferrer">View on GitHub</a>
    </div>
  );
}

export function AdminPage({ tab }: { tab: Tab }) {
  useTitle('Administration');
  const users = useQuery(queries.adminUsers());
  const rolesQ = useQuery(queries.adminRoles());
  const security = useQuery(queries.adminSecurity());
  const keepN = users.data?.settings.activity_keep, keepUnit = users.data?.settings.activity_unit;
  useEffect(() => { if (keepN && keepUnit) setState({ activityKeep: { n: keepN, unit: keepUnit } }); }, [keepN, keepUnit]);
  const error = users.error || rolesQ.error;
  if (error) return <div className={card}><Empty title="Couldn’t load administration"><p>{error.message}</p></Empty></div>;
  if (!users.data || !rolesQ.data) return <div className={pageLoading} />;
  const data = users.data;
  const checks = security.data || [];
  const warnings = checks.filter((c) => c.level === 'warn').length;

  let view: ReactNode;
  switch (tab) {
    case 'settings': view = <ServerSettingsView key={JSON.stringify(data.settings)} st={data.settings} />; break;
    case 'roles': view = <RolesView data={rolesQ.data} />; break;
    case 'sso': view = <SSOView />; break;
    case 'teams': view = <Teams />; break;
    case 'public-links': view = <PublicInventory />; break;
    case 'activity': view = <ActivityView endpoint="/api/admin/activity" admin />; break;
    case 'security': view = <SecurityView checks={checks} />; break;
    case 'backups': view = <BackupsView />; break;
    default: view = <UsersView data={data} />;
  }

  return (
    <>
      <div className={pageHead}>
        <h1 className="min-w-0 flex-1">Administration</h1>
        {tab === 'users' ? <Button variant="primary" onClick={() => userEditor(null, data.settings)}><Plus />Add user</Button> : null}
        {tab === 'roles' ? <Button variant="primary" onClick={() => roleEditor(null)}><Plus />New role</Button> : null}
      </div>
      <UpdateNotice />
      <div className="-mt-0.5 mb-[18px] flex gap-0.5 overflow-x-auto border-b">
        <TabLink tab="users" current={tab} href="/admin" icon={Users}>Users<Count>{data.users.length}</Count></TabLink>
        <TabLink tab="roles" current={tab} href="/admin/roles" icon={Shield}>Roles<Count>{rolesQ.data.roles.length}</Count></TabLink>
        <TabLink tab="settings" current={tab} href="/admin/settings" icon={Settings}>Server settings</TabLink>
        <TabLink tab="sso" current={tab} href="/admin/sso" icon={LogIn}>Single sign-on</TabLink>
        <TabLink tab="teams" current={tab} href="/admin/teams" icon={Users}>Teams</TabLink>
        <TabLink tab="public-links" current={tab} href="/admin/public-links" icon={Shield}>Public links</TabLink>
        <TabLink tab="activity" current={tab} href="/admin/activity" icon={Clock}>Activity</TabLink>
        <TabLink tab="backups" current={tab} href="/admin/backups" icon={DatabaseBackup}>Backups</TabLink>
        <TabLink tab="security" current={tab} href="/admin/security" icon={Lock}>Security{warnings ? <Count warn>{warnings}</Count> : null}</TabLink>
      </div>
      {view}
    </>
  );
}

