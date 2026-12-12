import { useQuery } from '@tanstack/react-query';
import { Copy, KeyRound, Monitor, Plus } from 'lucide-react';
import { useState, type FormEvent, type ReactNode } from 'react';
import { Check, copyText, fail, Field, LinkBox, METADATA_NOTE, toast, useTitle } from '@/components/common';
import { confirmDialog, modal, openDialog, Modal, passwordPrompt } from '@/components/dialogs';
import { THEMES, useTheme } from '@/components/shell';
import { api } from '@/lib/api';
import { describeUA, fmtDate, fmtSize, plural, timeAgo } from '@/lib/format';
import { qrSvg } from '@/lib/qr';
import { keys, loadStatus, queries, refresh } from '@/lib/query';
import { baseURL, can, getState, setUser, useAppState } from '@/lib/store';
import type { AppPassword, Perms, Session, User } from '@/lib/types';
import { saveBlob } from '@/lib/upload';

// permission key, label in the role editor, short form for summaries, group
export const PERM_INFO: [keyof Perms, string, string, string][] = [
  ['upload', 'Upload files', 'upload', 'Files'],
  ['organize', 'Create folders, rename and move', 'organize', 'Files'],
  ['delete', 'Delete files and folders', 'delete', 'Files'],
  ['share', 'Create share links', 'share', 'Sharing'],
  ['share_upload', 'Share links that accept uploads', 'upload links', 'Sharing'],
  ['drops', 'Create drops', 'drops', 'Drops'],
  ['webhooks', 'Drop webhooks', 'webhooks', 'Drops'],
  ['webdav', 'WebDAV access', 'WebDAV', 'Access'],
];

export function permText(perms: Perms = {}, isAdmin = false) {
  if (isAdmin) return 'Everything';
  const on = PERM_INFO.filter(([k]) => perms[k]).map(([, , short]) => short);
  if (!on.length) return 'Read only';
  if (on.length === PERM_INFO.length) return 'Everything except administration';
  const s = on.join(', ');
  return s[0].toUpperCase() + s.slice(1);
}

// settings-page section: label column on the left, content on the right
export function Section({ title, desc, children }: { title?: string; desc?: ReactNode; children: ReactNode }) {
  return (
    <section className="section">
      {title ? <header><h2>{title}</h2>{desc ? <p>{desc}</p> : null}</header> : <div />}
      <div className="stack">{children}</div>
    </section>
  );
}

export function SessionRow({ s, onRevoke }: { s: Session; onRevoke?: (s: Session) => void }) {
  return (
    <div className="row" style={{ padding: '10px 0', borderBottom: '1px solid var(--border)' }}>
      <span className="ficon"><Monitor /></span>
      <div className="grow" style={{ minWidth: 0 }}>
        <div style={{ fontWeight: 550 }}>
          {describeUA(s.user_agent)}
          {s.current ? <span className="badge ok" style={{ marginLeft: 8 }}>This device</span> : null}
        </div>
        <div className="small faint ellipsis">{`${s.ip || 'unknown IP'} · active ${timeAgo(s.last_seen_at || s.created_at)} · signed in ${fmtDate(s.created_at, false)}`}</div>
      </div>
      {onRevoke && !s.current ? <button className="btn sm" type="button" onClick={() => onRevoke(s)}>Sign out</button> : null}
    </div>
  );
}

function ProfileForm({ u }: { u: User }) {
  const [dname, setDname] = useState(u.display_name);
  const [email, setEmail] = useState(u.email);
  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      await api('PATCH', '/api/me', { display_name: dname, email });
      await loadStatus(); toast('Profile saved');
    } catch (ex) { fail(ex); }
  }
  return (
    <form className="stack" onSubmit={submit}>
      <div className="grid2">
        <Field label="Display name"><input className="input" value={dname} placeholder={u.username} autoComplete="name" onChange={(e) => setDname(e.target.value)} /></Field>
        <Field label="Email"><input className="input" type="email" value={email} placeholder="you@example.com" autoComplete="email" onChange={(e) => setEmail(e.target.value)} /></Field>
      </div>
      <div><button className="btn primary" type="submit">Save profile</button></div>
    </form>
  );
}

function PasswordForm() {
  const [cur, setCur] = useState('');
  const [nw, setNw] = useState('');
  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      await api('POST', '/api/me/password', { current: cur, new: nw });
      toast('Password changed. Other devices were signed out.');
      setCur(''); setNw(''); refresh(keys.sessions);
    } catch (ex) { fail(ex); }
  }
  return (
    <form className="stack" onSubmit={submit}>
      <div className="grid2">
        <Field label="Current password"><input className="input" type="password" autoComplete="current-password" value={cur} onChange={(e) => setCur(e.target.value)} /></Field>
        <Field label="New password"><input className="input" type="password" autoComplete="new-password" value={nw} onChange={(e) => setNw(e.target.value)} /></Field>
      </div>
      <div><button className="btn primary" type="submit">Change password</button></div>
    </form>
  );
}

function PrivacySetting({ u }: { u: User }) {
  const [on, setOn] = useState(!!u.strip_metadata);
  async function change(v: boolean) {
    setOn(v);
    try {
      await api('PATCH', '/api/me', { strip_metadata: v });
      setUser({ strip_metadata: v });
      toast(v ? 'Photos you upload will be cleaned' : 'Photos you upload are kept as they are');
    } catch (ex) { setOn(!v); fail(ex); }
  }
  return (
    <div className="stack" style={{ gap: 8 }}>
      <Check label="Remove location and camera details from photos I upload" checked={on} onChange={change} />
      <p className="small faint">{'Applies to uploads in the browser from now on. To clean a photo you already uploaded, use “Remove location and camera details” in its menu. Files you already have, and files added over WebDAV, are not changed. ' + METADATA_NOTE}</p>
    </div>
  );
}

function ThemePicker() {
  const [mode, setMode] = useTheme();
  return (
    <div className="segmented">
      {THEMES.map(([m, Ic, label]) => (
        <label key={m}>
          <input type="radio" name="theme" value={m} checked={m === mode} onChange={() => setMode(m)} />
          <span><Ic />{label}</span>
        </label>
      ))}
    </div>
  );
}

export function secretDialog(title: string, text: ReactNode, value: string, what: string, extra: { label: string; onClick: () => false }[] = []) {
  modal({
    title,
    children: <><p className="muted">{text}</p><pre className="codes">{value}</pre></>,
    actions: [...extra, { label: 'Copy', onClick: () => { void copyText(value, what); return false; } }, { label: 'Done', primary: true }],
  });
}

function recoveryCodesDialog(codes: string[]) {
  const text = codes.join('\n');
  secretDialog('Recovery codes', 'Each code signs you in once if you lose your phone. Keep them somewhere safe, such as a password manager. They are shown only now.', text, 'Codes', [{
    label: 'Download',
    onClick: () => {
      const app = getState().appName;
      saveBlob(new Blob([`${app} recovery codes for ${getState().user?.username}\n\n${text}\n`], { type: 'text/plain' }), `${app.replace(/[^\w.-]+/g, '-')}-recovery-codes.txt`);
      return false;
    },
  }]);
}

function TotpSetup({ setup, close }: { setup: { secret: string; uri: string }; close: () => void }) {
  const [code, setCode] = useState('');
  const grouped = setup.secret.match(/.{1,4}/g)?.join(' ') ?? setup.secret;
  return (
    <Modal
      title="Set up two-factor sign-in" close={close}
      actions={[{ label: 'Cancel' }, {
        label: 'Turn on', primary: true, submit: true,
        onClick: async () => {
          const r = await api<{ recovery_codes: string[] }>('POST', '/api/me/totp/enable', { code });
          await loadStatus();
          recoveryCodesDialog(r.recovery_codes);
        },
      }]}
    >
      <p className="muted">Scan this with an authenticator app (Aegis, 2FAS, Google Authenticator, 1Password, …), then enter the 6-digit code it shows.</p>
      <div className="qr" dangerouslySetInnerHTML={{ __html: qrSvg(setup.uri) }} />
      <details className="more">
        <summary>Can’t scan it?</summary>
        <div className="stack" style={{ marginTop: 8 }}>
          <p className="small muted">Enter this key in the app (time-based, 6 digits):</p>
          <div className="linkbox">
            <input className="input" value={grouped} readOnly data-select="no" />
            <button className="btn" type="button" onClick={() => copyText(setup.secret, 'Key')}><Copy />Copy</button>
          </div>
        </div>
      </details>
      <Field label="Code">
        <input className="input" autoComplete="one-time-code" inputMode="numeric" placeholder="123456" maxLength={8} required value={code} onChange={(e) => setCode(e.target.value)} />
      </Field>
    </Modal>
  );
}

async function totpSetupDialog() {
  try {
    const setup = await api<{ secret: string; uri: string }>('POST', '/api/me/totp/setup');
    openDialog((close) => <TotpSetup setup={setup} close={close} />);
  } catch (e) { fail(e); }
}

function TwoFactor({ u }: { u: User }) {
  if (!u.totp_enabled) return <div><button className="btn" type="button" onClick={totpSetupDialog}>Set up</button></div>;
  const left = u.recovery_left ?? 0;
  async function newCodes() {
    const pw = await passwordPrompt('New recovery codes', 'Your current codes stop working.', 'Create codes');
    if (pw == null) return;
    try {
      const r = await api<{ recovery_codes: string[] }>('POST', '/api/me/totp/recovery', { password: pw });
      await loadStatus(); recoveryCodesDialog(r.recovery_codes);
    } catch (e) { fail(e); }
  }
  async function turnOff() {
    const pw = await passwordPrompt('Turn off two-factor sign-in?', 'Signing in will only need your password.', 'Turn off');
    if (pw == null) return;
    try { await api('POST', '/api/me/totp/disable', { password: pw }); await loadStatus(); toast('Two-factor sign-in is off'); } catch (e) { fail(e); }
  }
  return (
    <div className="stack">
      <p><span className="badge ok">On</span> <span className="small muted">{`${plural(left, 'recovery code')} left`}</span></p>
      {left <= 3 ? <p className="small" style={{ color: 'var(--warn)' }}>You are running out of recovery codes. Create new ones.</p> : null}
      <div className="row">
        <button className="btn" type="button" onClick={newCodes}>New recovery codes</button>
        <button className="btn danger" type="button" onClick={turnOff}>Turn off</button>
      </div>
    </div>
  );
}

function NewAppPassword({ close }: { close: () => void }) {
  const [name, setName] = useState('');
  return (
    <Modal
      title="New app password" close={close}
      actions={[{ label: 'Cancel' }, {
        label: 'Create', primary: true, submit: true,
        onClick: async () => {
          const r = await api<{ app_password: AppPassword; password: string }>('POST', '/api/me/app-passwords', { name });
          refresh(keys.appPasswords);
          setTimeout(() => secretDialog(`App password for ${r.app_password.name}`, 'Enter it in the app together with your username. It is shown only now.', r.password, 'Password'));
        },
      }]}
    >
      <p className="muted">Create one per device, so you can remove it if the device is lost.</p>
      <Field label="Name"><input className="input" placeholder="e.g. Laptop, Phone, Backup job" maxLength={80} required value={name} onChange={(e) => setName(e.target.value)} /></Field>
    </Modal>
  );
}

function WebDav({ list, username }: { list: AppPassword[]; username: string }) {
  const url = `${baseURL().replace(/\/$/, '')}/dav/`;
  async function remove(p: AppPassword) {
    if (!(await confirmDialog(`Remove “${p.name}”?`, 'Anything signed in with it stops working.', { label: 'Remove' }))) return;
    try { await api('DELETE', `/api/me/app-passwords/${p.id}`); toast('App password removed'); refresh(keys.appPasswords); } catch (e) { fail(e); }
  }
  return (
    <div className="stack">
      <dl className="kv"><dt>Address</dt><dd><LinkBox url={url} name="WebDAV" /></dd><dt>Username</dt><dd>{username}</dd></dl>
      {list.length ? (
        <div>
          {list.map((p) => (
            <div key={p.id} className="row" style={{ padding: '10px 0', borderBottom: '1px solid var(--border)' }}>
              <span className="ficon"><KeyRound /></span>
              <div className="grow" style={{ minWidth: 0 }}>
                <div style={{ fontWeight: 550 }}>{p.name}</div>
                <div className="small faint ellipsis">
                  {`created ${fmtDate(p.created_at, false)} · ${p.last_used_at ? `used ${timeAgo(p.last_used_at)}${p.last_ip ? ' from ' + p.last_ip : ''}` : 'never used'}`}
                </div>
              </div>
              <button className="btn sm" type="button" onClick={() => remove(p)}>Remove</button>
            </div>
          ))}
        </div>
      ) : null}
      <div><button className="btn" type="button" onClick={() => openDialog((close) => <NewAppPassword close={close} />)}><Plus />New app password</button></div>
    </div>
  );
}

export function SettingsPage() {
  useTitle('Settings');
  const { user: u, version } = useAppState();
  const sessions = useQuery(queries.sessions());
  const webdav = can('webdav', u);
  const appPasswords = useQuery({ ...queries.appPasswords(), enabled: webdav });
  if (!u) return null;

  async function revoke(s: Session) {
    try { await api('DELETE', `/api/me/sessions/${s.id}`); toast('Signed out'); refresh(keys.sessions); } catch (ex) { fail(ex); }
  }

  return (
    <>
      <div className="page-head"><h1>Settings</h1></div>
      <div>
        <Section title="Account">
          <dl className="kv">
            <dt>Username</dt><dd>{u.username}</dd>
            <dt>Role</dt><dd>{u.is_admin ? 'Administrator' : u.role || 'None'}</dd>
            <dt>Can</dt><dd>{permText(u.perms, u.is_admin)}</dd>
            <dt>Storage</dt><dd>{u.quota ? `${fmtSize(u.used)} of ${fmtSize(u.quota)}` : `${fmtSize(u.used)}, no quota`}</dd>
          </dl>
        </Section>
        <Section title="Profile" desc="Shown to people who use your drops."><ProfileForm u={u} /></Section>
        <Section title="Password" desc="Changing it signs out your other devices."><PasswordForm /></Section>
        <Section title="Two-factor sign-in" desc="Asks for a code from an authenticator app after your password."><TwoFactor u={u} /></Section>
        <Section title="Privacy"><PrivacySetting u={u} /></Section>
        {webdav && appPasswords.data ? (
          <Section title="WebDAV" desc="Open your files as a network drive in Finder, Windows Explorer, a phone file manager or rclone. Sign in with your username and an app password.">
            <WebDav list={appPasswords.data} username={u.username} />
          </Section>
        ) : null}
        <Section title="Appearance"><ThemePicker /></Section>
        <Section title="Devices" desc="Where you are signed in.">
          <div style={{ marginTop: -10 }}>{(sessions.data || []).map((s) => <SessionRow key={s.id} s={s} onRevoke={revoke} />)}</div>
        </Section>
        <p className="version">{`tossr ${version}`}</p>
      </div>
    </>
  );
}
