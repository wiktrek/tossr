import { useQuery } from '@tanstack/react-query';
import {
  Ban, Check as CheckI, Clock, DatabaseBackup, KeyRound, Lock, Monitor, Pencil, Plus, RefreshCw, Search, Settings, Shield, Trash2, User as UserI, Users,
} from 'lucide-react';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { Check, copyText, Empty, fail, Field, RichText, SizeInput, toast, useTitle } from '@/components/common';
import { MenuButton, type MenuItem } from '@/components/menu';
import { confirmDialog, modal, openDialog, Modal } from '@/components/dialogs';
import { api } from '@/lib/api';
import { fmtSize, plural, timeAgo } from '@/lib/format';
import { keys, loadStatus, queries, queryClient, refresh } from '@/lib/query';
import { Link } from '@/lib/router';
import { baseURL, displayName, getState, setState } from '@/lib/store';
import type { ActivityUnit, AdminUser, AdminUsersResponse, Perms, Role, RolesResponse, SecurityCheck, ServerSettings, Session, User } from '@/lib/types';
import { cn } from '@/lib/utils';
import { ActivityView } from './activity';
import { BackupsView } from './admin-backups';
import { PERM_INFO, permText, Section, SessionRow } from './settings';

const reloadUsers = () => refresh(keys.adminUsers);
const reloadRoles = () => refresh(keys.adminRoles, keys.adminUsers);
const roles = () => queryClient.getQueryData<RolesResponse>(keys.adminRoles) ?? { roles: [], default_role: '' };

function RoleSelect({ value, onChange, admin = false, disabled = false }: { value: string; onChange: (v: string) => void; admin?: boolean; disabled?: boolean }) {
  return (
    <select className="input" value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
      {admin ? <option value="@admin">Administrator</option> : null}
      {roles().roles.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
    </select>
  );
}

// ---- roles

function RolesView({ data }: { data: RolesResponse }) {
  return (
    <div className="stack">
      <p className="muted">Roles decide what accounts can do. Administrators can do everything and manage the server.</p>
      <div className="card">
        <table className="table">
          <thead><tr><th>Role</th><th className="hide-sm">Allows</th><th className="num">Accounts</th><th /></tr></thead>
          <tbody>
            {data.roles.map((r) => (
              <tr key={r.id} className="clickable" onClick={() => roleEditor(r)}>
                <td><div className="row"><span className="label">{r.name}</span>{r.id === data.default_role ? <span className="badge tag">default</span> : null}</div></td>
                <td className="hide-sm small muted">{permText(r.perms)}{r.max_share_days ? `; links up to ${plural(r.max_share_days, 'day')}` : ''}</td>
                <td className="num">{plural(r.users, 'user')}</td>
                <td className="actions" onClick={(e) => e.stopPropagation()}>
                  <MenuButton items={() => [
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
      <Field label="Name"><input className="input" value={name} required maxLength={40} placeholder="e.g. Family" onChange={(e) => setName(e.target.value)} /></Field>
      <div className="grid2" style={{ gap: '18px 24px' }}>
        {groups.map((g) => (
          <div key={g} className="stack" style={{ gap: 6 }}>
            <div className="section-title">{g}</div>
            {PERM_INFO.filter((p) => p[3] === g).map(([k, label]) => (
              <Check key={k} label={label} checked={!!perms[k]} onChange={(v) => setPerms({ ...perms, [k]: v })} />
            ))}
            {g === 'Sharing' ? (
              <Field label="Longest link lifetime (days)" style={{ maxWidth: 220, marginTop: 4 }}>
                <input className="input" type="number" min="0" max="3650" placeholder="No limit" value={days} onChange={(e) => setDays(e.target.value)} />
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
          <p className="muted">{`${plural(role.users, 'account')} ${role.users === 1 ? 'has' : 'have'} this role.`}</p>
          <Field label="Move them to">
            <select className="input" value={moveTo} onChange={(e) => setMoveTo(e.target.value)}>
              {others.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
            </select>
          </Field>
        </>
      ) : <p className="muted">No accounts use this role.</p>}
    </Modal>
  );
}

const deleteRoleDialog = (r: Role) => openDialog((close) => <DeleteRole role={r} close={close} />);

// ---- security

function SecurityView({ checks }: { checks: SecurityCheck[] }) {
  if (!checks.length) {
    return <div className="card"><Empty title="No problems found"><p>tossr checks its setup each time you open this page.</p></Empty></div>;
  }
  const order = { warn: 0, info: 1 };
  return (
    <div className="stack" style={{ gap: 10 }}>
      {[...checks].sort((a, b) => order[a.level] - order[b.level]).map((c, i) => (
        <div key={i} className={`card check ${c.level}`}>
          <div className="row" style={{ alignItems: 'flex-start' }}>
            <span className="ficon">{c.level === 'warn' ? <Shield /> : <CheckI />}</span>
            <div className="grow"><div className="title">{c.title}</div><p className="small muted"><RichText text={c.detail} /></p></div>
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
    children: <><p className="muted">Shown only once.</p><div className="card pad mono" style={{ whiteSpace: 'pre-wrap', background: 'var(--surface-2)' }}>{text}</div></>,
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
  const stat = (k: string, v: ReactNode) => <div className="stat"><div className="k">{k}</div><div className="v">{v}</div></div>;
  return (
    <div className="stack" style={{ gap: 16 }}>
      {st.available === false ? (
        <div className="notice"><b>File storage is unavailable. </b>{`Uploads and downloads are paused until ${st.path} is reachable again. If it is a network share, check that it is mounted.`}</div>
      ) : null}
      <div className="card stats">
        {stat('Active users', <>{active}{active !== data.users.length ? <small>{` of ${data.users.length}`}</small> : null}</>)}
        {stat('Stored', fmtSize(data.total_used))}
        {st.total ? stat('Free on storage', <>{fmtSize(st.free)}<small>{` of ${fmtSize(st.total)}`}</small></>) : null}
        <div className="stat grow" style={{ minWidth: 200 }}><div className="k">Files stored in</div><div className="mono ellipsis" title={where} style={{ marginTop: 3 }}>{where}</div></div>
      </div>
      <div className="row">
        <div className="search" style={{ width: 280 }}><Search /><input className="input" type="search" placeholder="Filter users" value={filter} onChange={(e) => setFilter(e.target.value)} /></div>
      </div>
      <div className="card">
        <table className="table">
          <thead><tr><th>User</th><th className="hide-sm">Role</th><th className="hide-sm">Storage</th><th className="hide-sm">Last login</th><th /></tr></thead>
          <tbody>
            {list.map((u) => <UserRow key={u.id} u={u} me={me} settings={data.settings} />)}
            {!list.length ? <tr><td colSpan={5}><Empty style={{ padding: 24 }}>No users match.</Empty></td></tr> : null}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function UserRow({ u, me, settings }: { u: AdminUser; me: string; settings: ServerSettings }) {
  const pct = u.quota ? Math.min(100, (u.used / u.quota) * 100) : 0;
  return (
    <tr className={cn(u.disabled && 'dim')}>
      <td>
        <div className="fname">
          <div style={{ minWidth: 0 }}>
            <div className="row wrap" style={{ gap: 6 }}>
              <span className="label">{displayName(u)}</span>
              {u.id === me ? <span className="faint small">(you)</span> : null}
              {u.disabled ? <span className="badge danger">Disabled</span> : null}
              {u.must_change_password ? <span className="badge warn">Must change password</span> : null}
              {u.totp_enabled ? <span className="badge tag" title="Two-factor sign-in is on">2FA</span> : null}
            </div>
            <div className="small faint ellipsis">{`@${u.username}${u.email ? ' · ' + u.email : ''}`}</div>
          </div>
        </div>
      </td>
      <td className="hide-sm small" title={permText(u.perms, u.is_admin)}>{u.is_admin ? 'Administrator' : u.role || <span className="faint">no role</span>}</td>
      <td className="hide-sm" style={{ minWidth: 150 }}>
        <div className="small">{fmtSize(u.used)}<span className="faint">{u.quota ? ` / ${fmtSize(u.quota)}` : ' · unlimited'}</span></div>
        {u.quota ? <div className={cn('meter', pct > 95 ? 'danger' : pct > 80 && 'warn')} style={{ margin: '4px 0 0' }}><div style={{ width: `${pct}%` }} /></div> : null}
      </td>
      <td className="hide-sm small muted">
        {u.last_login_at ? timeAgo(u.last_login_at) : 'never'}
        {u.sessions ? <div className="faint">{`${u.sessions} device${u.sessions > 1 ? 's' : ''}`}</div> : null}
      </td>
      <td className="actions"><MenuButton items={() => userMenu(u, me, settings)} /></td>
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
    !self && !u.must_change_password && { icon: RefreshCw, label: 'Require password change', action: () => patch({ must_change_password: true }, 'They’ll have to change it at next login') },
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
      <p className="muted">{`Permanently deletes ${plural(u.files, 'file')} (${fmtSize(u.used)}), ${plural(u.drops, 'drop')} and ${plural(u.shares, 'link')}.`}</p>
      <Field label={`Type ${u.username} to confirm`}>
        <input className="input" placeholder={u.username} autoComplete="off" data-select="no" value={typed} onChange={(e) => setTyped(e.target.value)} />
      </Field>
    </Modal>
  );
}

async function sessionsDialog(u: AdminUser) {
  let list: Session[];
  try { list = await api<Session[]>('GET', `/api/admin/users/${u.id}/sessions`); } catch (e) { return fail(e); }
  modal({
    title: `Devices: ${displayName(u)}`,
    children: list.length ? <div>{list.map((s) => <SessionRow key={s.id} s={s} />)}</div> : <p className="muted">Not signed in anywhere.</p>,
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
      <div className="grid2">
        <Field label="Username"><input className="input" value={f.username} autoComplete="off" required placeholder="e.g. anna" onChange={(e) => set('username')(e.target.value)} /></Field>
        <Field label="Display name"><input className="input" value={f.display_name} autoComplete="off" placeholder="e.g. Anna Kowalska" onChange={(e) => set('display_name')(e.target.value)} /></Field>
        <Field label="Email"><input className="input" type="email" value={f.email} autoComplete="off" placeholder="Optional" onChange={(e) => set('email')(e.target.value)} /></Field>
        <Field label="Storage quota"><SizeInput value={u.quota} onChange={set('quota')} placeholder="Unlimited" /></Field>
      </div>
      <Field label={isNew ? 'Password' : 'New password'}>
        <div className="inline-group">
          <input className="input" type="text" autoComplete="off" placeholder={isNew ? '' : 'Unchanged'} value={f.password} onChange={(e) => set('password')(e.target.value)} />
          <button className="btn" type="button" onClick={() => set('password')(randomPassword())}><RefreshCw />Generate</button>
        </div>
      </Field>
      <Check label="Change at next login" checked={f.must_change} onChange={set('must_change')} />
      <Field label="Role" hint={isAdmin ? 'Can do everything, including managing users and server settings.' : role ? permText(role.perms) : ''}>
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
      <Section title="General" desc="The name appears in the sidebar, page titles, sign-in pages, upload pages and notifications. The public URL is used in copied links. Leave it empty to use the address in the browser.">
        <Field label="App name"><input className="input" value={f.app_name} maxLength={40} placeholder="tossr" onChange={(e) => set('app_name')(e.target.value)} /></Field>
        <Field label="Public URL"><input className="input" value={f.base_url} placeholder={location.origin} onChange={(e) => set('base_url')(e.target.value)} /></Field>
        <div className="grid2">
          <Field label="Login lasts (days)"><input className="input" type="number" min="1" max="365" value={f.session_days} onChange={num('session_days')} /></Field>
          <Field label="Keep activity for">
            <div className="row">
              <input className="input" type="number" min="1" max={ACTIVITY_MAX[f.activity_unit]} value={f.activity_keep} onChange={num('activity_keep')} />
              <select className="input" style={{ width: 'auto' }} value={f.activity_unit} onChange={(e) => set('activity_unit')(e.target.value as ActivityUnit)}>
                <option value="day">days</option>
                <option value="month">months</option>
                <option value="year">years</option>
              </select>
            </div>
          </Field>
        </div>
        <Check label="Allow public sign-up" checked={f.signup} onChange={set('signup')} />
      </Section>
      <Section title="Uploads" desc="Keep the chunk size below your reverse proxy’s request body limit.">
        <div className="grid2">
          <Field label="Max file size"><SizeInput value={st.max_file_size} onChange={set('max_file_size')} placeholder="Unlimited" /></Field>
          <Field label="Chunk size"><SizeInput value={st.chunk_size} onChange={set('chunk_size')} placeholder="8" /></Field>
          <Field label="Parallel uploads"><input className="input" type="number" min="1" max="10" value={f.parallel_uploads} onChange={num('parallel_uploads')} /></Field>
        </div>
      </Section>
      <Section title="New users" desc="Defaults for accounts created from now on.">
        <div className="grid2">
          <Field label="Role"><RoleSelect value={f.default_role} onChange={set('default_role')} /></Field>
          <Field label="Default quota"><SizeInput value={st.default_quota} onChange={set('default_quota')} placeholder="Unlimited" /></Field>
        </div>
      </Section>
      <Section><div><button className="btn primary" type="submit">Save settings</button></div></Section>
    </form>
  );
}

// ---- page

type Tab = 'users' | 'roles' | 'settings' | 'activity' | 'security' | 'backups';

function TabLink({ tab, current, href, icon: Ic, children }: { tab: Tab; current: Tab; href: string; icon: typeof Users; children: ReactNode }) {
  return <Link href={href} className={cn(tab === current && 'active')}><Ic />{children}</Link>;
}

export function AdminPage({ tab }: { tab: Tab }) {
  useTitle('Administration');
  const users = useQuery(queries.adminUsers());
  const rolesQ = useQuery(queries.adminRoles());
  const security = useQuery(queries.adminSecurity());
  const keepN = users.data?.settings.activity_keep, keepUnit = users.data?.settings.activity_unit;
  useEffect(() => { if (keepN && keepUnit) setState({ activityKeep: { n: keepN, unit: keepUnit } }); }, [keepN, keepUnit]);
  const error = users.error || rolesQ.error;
  if (error) return <div className="card"><Empty title="Couldn’t load administration"><p>{error.message}</p></Empty></div>;
  if (!users.data || !rolesQ.data) return <div className="page-loading" />;
  const data = users.data;
  const checks = security.data || [];
  const warnings = checks.filter((c) => c.level === 'warn').length;

  let view: ReactNode;
  switch (tab) {
    case 'settings': view = <ServerSettingsView key={JSON.stringify(data.settings)} st={data.settings} />; break;
    case 'roles': view = <RolesView data={rolesQ.data} />; break;
    case 'activity': view = <ActivityView endpoint="/api/admin/activity" admin />; break;
    case 'security': view = <SecurityView checks={checks} />; break;
    case 'backups': view = <BackupsView />; break;
    default: view = <UsersView data={data} />;
  }

  return (
    <>
      <div className="page-head">
        <h1 className="grow">Administration</h1>
        {tab === 'users' ? <button className="btn primary" onClick={() => userEditor(null, data.settings)}><Plus />Add user</button> : null}
        {tab === 'roles' ? <button className="btn primary" onClick={() => roleEditor(null)}><Plus />New role</button> : null}
      </div>
      <div className="tabs">
        <TabLink tab="users" current={tab} href="/admin" icon={Users}>Users<span className="count">{data.users.length}</span></TabLink>
        <TabLink tab="roles" current={tab} href="/admin/roles" icon={Shield}>Roles<span className="count">{rolesQ.data.roles.length}</span></TabLink>
        <TabLink tab="settings" current={tab} href="/admin/settings" icon={Settings}>Server settings</TabLink>
        <TabLink tab="activity" current={tab} href="/admin/activity" icon={Clock}>Activity</TabLink>
        <TabLink tab="backups" current={tab} href="/admin/backups" icon={DatabaseBackup}>Backups</TabLink>
        <TabLink tab="security" current={tab} href="/admin/security" icon={Lock}>Security{warnings ? <span className="count warn">{warnings}</span> : null}</TabLink>
      </div>
      {view}
    </>
  );
}

