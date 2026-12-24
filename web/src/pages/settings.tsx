import { tr } from '@/lib/language';
import { useQuery } from '@tanstack/react-query';
import { Copy, KeyRound, LogIn, Monitor, MonitorSmartphone, Plus, type LucideIcon } from 'lucide-react';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { Badge, Check, copyText, fail, Field, LinkBox, METADATA_NOTE, More, RowIcon, Segmented, toast, useTitle } from '@/components/common';
import { QR } from '@/components/qr-dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { confirmDialog, modal, openDialog, Modal, passwordPrompt } from '@/components/dialogs';
import { passkey } from '@/lib/passkey';
import { logout, THEMES, useTheme } from '@/components/shell';
import { api } from '@/lib/api';
import { EXAMPLES, useExample } from '@/lib/examples';
import { describeUA, fmtDate, fmtSize, plural, timeAgo } from '@/lib/format';
import { qrSvg } from '@/lib/qr';
import { keys, loadStatus, queries, queryClient, refresh } from '@/lib/query';
import { takeParam } from '@/lib/router';
import { baseURL, can, getState, setUser, useAppState } from '@/lib/store';
import type { AppPassword, Identity, Perms, Session, SSOButton, UpdateInfo, User } from '@/lib/types';
import { saveBlob } from '@/lib/upload';
import { grid2, pageHead } from '@/lib/styles';
import { cn } from '@/lib/utils';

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
    <section className="grid grid-cols-[200px_1fr] gap-6 border-t py-5 first:border-t-0 first:pt-1 max-lg:grid-cols-1 max-lg:gap-3">
      {title ? <header><h2 className="text-base">{title}</h2>{desc ? <p className="mt-[3px] text-sm text-fg-3">{desc}</p> : null}</header> : <div />}
      <div className="flex max-w-[520px] flex-col gap-3">{children}</div>
    </section>
  );
}

// one line in a list of things: icon, name, details, then actions
export function ItemRow({ icon, title, meta, titleClassName, children }: {
  icon: LucideIcon; title: ReactNode; meta: ReactNode; titleClassName?: string; children?: ReactNode;
}) {
  return (
    <div className="flex items-center gap-2 border-b py-2.5">
      <RowIcon icon={icon} />
      <div className="min-w-0 flex-1">
        <div className={cn('font-[550]', titleClassName)}>{title}</div>
        <div className="truncate text-sm text-fg-3">{meta}</div>
      </div>
      {children}
    </div>
  );
}

// key/value list, e.g. account details
export const KV = 'grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-md [&_dd]:min-w-0 [&_dd]:[overflow-wrap:anywhere] [&_dt]:text-fg-3';

export function SessionRow({ s, onRevoke }: { s: Session; onRevoke?: (s: Session) => void }) {
  return (
    <ItemRow
      icon={Monitor}
      title={<>{describeUA(s.user_agent)}{s.current ? <Badge tone="ok" className="ml-2">This device</Badge> : null}</>}
      meta={`${s.ip || 'unknown IP'} · active ${timeAgo(s.last_seen_at || s.created_at)} · signed in ${fmtDate(s.created_at, false)}`}
    >
      {onRevoke && !s.current ? <Button size="sm" type="button" onClick={() => onRevoke(s)}>Sign out</Button> : null}
    </ItemRow>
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
    <form className="flex flex-col gap-3" onSubmit={submit}>
      <div className={grid2}>
        <Field label="Display name"><Input value={dname} placeholder={u.username} autoComplete="name" onChange={(e) => setDname(e.target.value)} /></Field>
        <Field label="Email"><Input type="email" value={email} placeholder="you@example.com" autoComplete="email" onChange={(e) => setEmail(e.target.value)} /></Field>
      </div>
      <div><Button variant="primary" type="submit">Save profile</Button></div>
    </form>
  );
}

// accounts created through single sign-on have no password until they set one here
function PasswordForm({ hasPassword }: { hasPassword: boolean }) {
  const [cur, setCur] = useState('');
  const [nw, setNw] = useState('');
  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      await api('POST', '/api/me/password', { current: cur, new: nw });
      toast(hasPassword ? 'Password changed. Other devices were signed out.' : 'Password set. Other devices were signed out.');
      setCur(''); setNw(''); refresh(keys.sessions);
      if (!hasPassword) await loadStatus();
    } catch (ex) { fail(ex); }
  }
  return (
    <form className="flex flex-col gap-3" onSubmit={submit}>
      <div className={grid2}>
        {hasPassword ? <Field label="Current password"><Input type="password" autoComplete="current-password" value={cur} onChange={(e) => setCur(e.target.value)} /></Field> : null}
        <Field label="New password"><Input type="password" autoComplete="new-password" value={nw} onChange={(e) => setNw(e.target.value)} /></Field>
      </div>
      <div><Button variant="primary" type="submit">{hasPassword ? 'Change password' : 'Set password'}</Button></div>
    </form>
  );
}

function LinkedAccounts({ list, providers }: { list: Identity[]; providers: SSOButton[] }) {
  async function link(p: SSOButton) {
    try {
      const r = await api<{ url: string }>('POST', `/api/me/sso/${encodeURIComponent(p.id)}`);
      location.href = r.url;
    } catch (e) { fail(e); }
  }
  async function unlink(i: Identity) {
    if (!(await confirmDialog(`Remove ${i.provider_name}?`, `You won’t be able to sign in with this ${i.provider_name} account any more.`, { label: 'Remove' }))) return;
    try { await api('DELETE', `/api/me/identities/${i.id}`); toast('Removed'); refresh(keys.identities); } catch (e) { fail(e); }
  }
  const unlinked = providers.filter((p) => !list.some((i) => i.provider === p.id));
  return (
    <div className="flex flex-col gap-3">
      {list.length ? (
        <div>
          {list.map((i) => (
            <ItemRow
              key={i.id} icon={LogIn} title={i.provider_name}
              meta={[i.email, `linked ${fmtDate(i.created_at, false)}`, i.last_used_at ? `used ${timeAgo(i.last_used_at)}` : 'never used'].filter(Boolean).join(' · ')}
            >
              <Button size="sm" type="button" onClick={() => unlink(i)}>Remove</Button>
            </ItemRow>
          ))}
        </div>
      ) : null}
      {unlinked.length ? (
        <div className="flex items-center gap-2">{unlinked.map((p) => <Button key={p.id} type="button" onClick={() => link(p)}><Plus />{`Link ${p.name}`}</Button>)}</div>
      ) : null}
    </div>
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
    <div className="flex flex-col gap-2">
      <Check label="Remove location and camera details from photos I upload" checked={on} onChange={change} />
      <p className="text-sm text-fg-3">{'Only affects new uploads in the browser. ' + METADATA_NOTE}</p>
    </div>
  );
}

function ThemePicker() {
  const [mode, setMode] = useTheme();
  return (
    <Segmented name="theme" value={mode} options={THEMES} onChange={setMode} />
  );
}

export function secretDialog(title: string, text: ReactNode, value: string, what: string, extra: { label: string; onClick: () => false }[] = []) {
  modal({
    title,
    children: <><p className="text-fg-2">{text}</p><pre className="columns-2 rounded-sm bg-surface-2 px-4 py-3 text-center font-mono text-base leading-[1.7]">{value}</pre></>,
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
      <p className="text-fg-2">Scan this with an authenticator app, then enter the 6-digit code.</p>
      <div className={QR} dangerouslySetInnerHTML={{ __html: qrSvg(setup.uri) }} />
      <More summary="Can’t scan it?">
        <div className="mt-2 flex flex-col gap-3">
          <p className="text-sm text-fg-2">Or enter this key in the app:</p>
          <div className="flex gap-1.5">
            <Input code className="flex-1" value={grouped} readOnly data-select="no" />
            <Button type="button" onClick={() => copyText(setup.secret, 'Key')}><Copy />Copy</Button>
          </div>
        </div>
      </More>
      <Field label="Code">
        <Input autoComplete="one-time-code" inputMode="numeric" placeholder="123456" maxLength={8} required value={code} onChange={(e) => setCode(e.target.value)} />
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
  if (!u.has_password && !u.totp_enabled) return <p className="text-sm text-fg-2">Your sign-in provider handles this. Set a password to use it here too.</p>;
  if (!u.totp_enabled) return <div><Button type="button" onClick={totpSetupDialog}>Set up</Button></div>;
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
    <div className="flex flex-col gap-3">
      <p><Badge tone="ok">On</Badge> <span className="text-sm text-fg-2">{`${plural(left, 'recovery code')} left`}</span></p>
      {left <= 3 ? <p className="text-sm text-warn">Few recovery codes left. Create new ones.</p> : null}
      <div className="flex items-center gap-2">
        <Button type="button" onClick={newCodes}>New recovery codes</Button>
        <Button variant="danger" type="button" onClick={turnOff}>Turn off</Button>
      </div>
    </div>
  );
}

function NewAppPassword({ close }: { close: () => void }) {
  const exDevice = useExample(EXAMPLES.device);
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
      <p className="text-fg-2">Use a separate one for each device.</p>
      <Field label="Name"><Input placeholder={`e.g. ${exDevice}`} maxLength={80} required value={name} onChange={(e) => setName(e.target.value)} /></Field>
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
    <div className="flex flex-col gap-3">
      <dl className={KV}><dt>Address</dt><dd><LinkBox url={url} name="WebDAV" /></dd><dt>Username</dt><dd>{username}</dd></dl>
      {list.length ? (
        <div>
          {list.map((p) => (
            <ItemRow
              key={p.id} icon={KeyRound} title={p.name}
              meta={`created ${fmtDate(p.created_at, false)} · ${p.last_used_at ? `used ${timeAgo(p.last_used_at)}${p.last_ip ? ' from ' + p.last_ip : ''}` : 'never used'}`}
            >
              <Button size="sm" type="button" onClick={() => remove(p)}>Remove</Button>
            </ItemRow>
          ))}
        </div>
      ) : null}
      <div><Button type="button" onClick={() => openDialog((close) => <NewAppPassword close={close} />)}><Plus />New app password</Button></div>
    </div>
  );
}

type LoginCode = { code: string; expires_at: number };

// A one-time code for signing in on a device without typing the password there.
function LoginCodeDialog({ first, close }: { first: LoginCode; close: () => void }) {
  const [c, setC] = useState(first);
  const [nowS, setNowS] = useState(() => Date.now() / 1000);
  useEffect(() => {
    const t = setInterval(() => setNowS(Date.now() / 1000), 1000);
    return () => clearInterval(t);
  }, []);
  // closing the dialog, however it's closed, cancels a code that wasn't used; the new device shows up in the list
  const finish = () => {
    close();
    void api('DELETE', '/api/me/login-codes').catch(() => {});
    refresh(keys.sessions);
  };
  const left = Math.max(0, Math.round(c.expires_at - nowS));
  const url = `${baseURL().replace(/\/$/, '')}/login?code=${encodeURIComponent(c.code)}`;
  return (
    <Modal
      title="Sign in on another device" close={finish}
      actions={left ? [{ label: 'Done', primary: true }] : [{ label: 'Close' }, {
        label: 'New code', primary: true,
        onClick: async () => { setC(await api<LoginCode>('POST', '/api/me/login-codes')); return false; },
      }]}
    >
      <p className="text-fg-2">Enter this code on the other device, or scan the QR code.</p>
      <p className={cn('text-center font-mono text-3xl font-semibold tracking-[0.15em] select-all', !left && 'text-fg-3 line-through')}>{c.code}</p>
      <p className="text-center text-sm text-fg-2">
        {left ? `Works once, for ${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')} more` : 'This code has expired.'}
      </p>
      {left ? <div className={QR} dangerouslySetInnerHTML={{ __html: qrSvg(url) }} /> : null}
      <p className="text-sm text-fg-3">Only use it on a device you trust.</p>
    </Modal>
  );
}

async function loginCodeDialog() {
  try {
    const first = await api<LoginCode>('POST', '/api/me/login-codes');
    openDialog((close) => <LoginCodeDialog first={first} close={close} />);
  } catch (e) { fail(e); }
}

// the running version; admins also see what GitHub has
function VersionLine({ version, admin }: { version: string; admin: boolean }) {
  const { data } = useQuery({ ...queries.adminVersion(), enabled: admin });
  const [busy, setBusy] = useState(false);
  const recheck = async () => {
    setBusy(true);
    try { queryClient.setQueryData(keys.adminVersion, await api<UpdateInfo>('GET', '/api/admin/version?refresh=1')); } catch (e) { fail(e); }
    setBusy(false);
  };
  let status: ReactNode = null;
  if (admin && data) {
    if (data.outdated) status = <>{' · '}<a className="text-warn" href={data.url} target="_blank" rel="noopener noreferrer">{`${data.latest} is available`}</a></>;
    else if (data.error && !data.latest) status = ` · couldn’t check for updates`;
    else if (data.latest) status = ` · up to date (latest ${data.latest})`;
    else status = ' · couldn’t read the latest version';
  }
  return (
    <p className="text-xs text-fg-3">
      {`tossr ${version}`}{status}
      {admin ? <>{' · '}<button type="button" className="underline-offset-2 hover:underline disabled:opacity-60" disabled={busy} onClick={recheck}>Check now</button></> : null}
    </p>
  );
}

export function SettingsPage() {
  useTitle('Settings');
  const { user: u, version, sso } = useAppState();
  const sessions = useQuery({ ...queries.sessions(), refetchInterval: 30000 });
  const identities = useQuery(queries.identities());
  // back from linking an account at a provider
  useEffect(() => {
    const err = takeParam('sso_error'), linked = takeParam('sso_linked');
    if (err) toast.error(err);
    if (linked) toast(`${linked} linked. You can now sign in with it.`);
  }, []);
  const webdav = can('webdav', u);
  const appPasswords = useQuery({ ...queries.appPasswords(), enabled: webdav });
  if (!u) return null;

  async function revokeOthers() {
    if (!await confirmDialog('Sign out all other devices?', 'This browser will stay signed in.', {label: 'Sign out'})) return;
    try {
      const result = await api<{revoked: number}>('DELETE', '/api/me/sessions');
      toast(`Signed out ${plural(result.revoked, 'device')}`);
      refresh(keys.sessions, ['activity']);
    } catch (e) { fail(e); }
  }
  async function revoke(s: Session) {
    try { await api('DELETE', `/api/me/sessions/${s.id}`); toast('Signed out'); refresh(keys.sessions); } catch (ex) { fail(ex); }
  }

  return (
    <>
      <div className={pageHead}><h1>{tr('Settings')}</h1></div>
      <div>
        <Section title="Account">
          <dl className={KV}>
            <dt>Username</dt><dd>{u.username}</dd>
            <dt>Role</dt><dd>{u.is_admin ? 'Administrator' : u.role || 'None'}</dd>
            <dt>Can</dt><dd>{permText(u.perms, u.is_admin)}</dd>
            <dt>{tr('Storage')}</dt><dd>{u.quota ? `${fmtSize(u.used)} of ${fmtSize(u.quota)}` : `${fmtSize(u.used)}, no quota`}</dd>
          </dl>
        </Section>
        <Section title="Profile" desc="Shown to people who use your drops."><ProfileForm u={u} /></Section>
        <Section title="Password" desc={u.has_password ? 'Changing it signs out your other devices.' : 'Set one to sign in without single sign-on.'}>
          <PasswordForm hasPassword={!!u.has_password} />
        </Section>
        {sso.length || identities.data?.length ? (
          <Section title="Single sign-on">
            <LinkedAccounts list={identities.data || []} providers={sso} />
          </Section>
        ) : null}
        <Section title="Two-factor sign-in"><TwoFactor u={u} /></Section>
        <Section title="Privacy"><PrivacySetting u={u} /></Section>
        {webdav && appPasswords.data ? (
          <Section title="WebDAV" desc="Use your files as a network drive. Sign in with your username and an app password.">
            <WebDav list={appPasswords.data} username={u.username} />
          </Section>
        ) : null}
        <Section title="Appearance"><ThemePicker /></Section>
        <Section title="Passkeys and trusted devices"><DeviceSecurity /></Section>
        <Section title="Upload recovery" desc="Keep local copies of pending uploads in this browser to resume after restarting. Use only on a private device.">
          <label><input type="checkbox" defaultChecked={localStorage.getItem('resume:'+u.id)==='yes'} onChange={e=>localStorage.setItem('resume:'+u.id,e.target.checked?'yes':'no')} /> Resume uploads after restart</label>
        </Section>
        <Section title="Devices">
          {sessions.error && <p>{sessions.error.message}</p>}
          {sessions.data?.some(s => !s.current) && <div><Button onClick={revokeOthers}>Sign out all other devices</Button></div>}
          <div className="-mt-2.5">{(sessions.data || []).map((s) => <SessionRow key={s.id} s={s} onRevoke={revoke} />)}</div>
          <div><Button type="button" onClick={loginCodeDialog}><MonitorSmartphone />Sign in on another device</Button></div>
        </Section>
        <VersionLine version={version} admin={!!u.is_admin} />
      </div>
    </>
  );
}

export function FactorGate({mode}:{mode:string}) {
  const [code,setCode]=useState('');
  return <div className="mx-auto mt-20 grid max-w-sm gap-4 p-5">
    <h1>Two-factor sign-in required</h1>
    {mode==='setup' ? <Button onClick={totpSetupDialog}>Set up authenticator</Button> :
      <form className="grid gap-3" onSubmit={async e=>{
        e.preventDefault();
        try {await api('POST','/api/me/verify',{code}); await loadStatus();} catch(err){fail(err);}
      }}>
        <Input autoComplete="one-time-code" placeholder="Authenticator or recovery code" value={code} onChange={e=>setCode(e.target.value)} />
        <Button type="submit">Verify</Button>
      </form>}
    <Button onClick={logout}>Sign out</Button>
  </div>;
}

function DeviceSecurity(){
  const trust=useQuery({queryKey:['trust'],queryFn:()=>api<boolean>('GET','/api/me/trust')});
  async function change(method:string){
    try {await api(method,'/api/me/trust');await trust.refetch();toast('Trusted devices updated');}catch(e){fail(e);}
  }
  async function register(){
    const pw=await passwordPrompt('Add a passkey','Confirm your password to register this device.','Continue');
    if(!pw)return;
    try {await passkey(pw);toast('Passkey added');}catch(e){fail(e);}
  }
  return <>
    <div className="flex flex-wrap gap-2">
      <Button onClick={register}>Add passkey</Button>
      <Button onClick={async()=>{
        if(!await confirmDialog('Remove all passkeys?','Your password and authenticator will still work.'))return;
        try{await api('DELETE','/api/me/passkeys');toast('Passkeys removed');}catch(e){fail(e);}
      }}>Remove all passkeys</Button>
    </div>
    <p>Trust suppresses new-device alerts for 90 days. Two-factor verification still applies.</p>
    <div className="flex flex-wrap gap-2">
      <Button disabled={trust.data} onClick={()=>change('POST')}>{trust.data?'Device trusted':'Trust this device'}</Button>
      <Button onClick={()=>change('DELETE')}>Forget all devices</Button>
    </div>
  </>;
}
