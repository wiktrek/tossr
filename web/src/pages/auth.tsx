import { LogIn, MonitorSmartphone } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { Brand, Field, useTitle } from '@/components/common';
import { Button, buttonVariants } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { passkey } from '@/lib/passkey';
import { logout } from '@/components/shell';
import { api, ApiError, errorMessage } from '@/lib/api';
import { loadStatus } from '@/lib/query';
import { Link, navigate, useParamOnce } from '@/lib/router';
import { useAppState } from '@/lib/store';
import { card, errorBox, noticeSmall } from '@/lib/styles';
import { cn } from '@/lib/utils';

const AUTH = 'grid min-h-screen place-items-center p-5';
const AUTH_CARD = cn(card, 'w-full max-w-[360px] p-6');
const BRAND = 'pb-1 text-xl';
const LEAD = 'mb-5 text-fg-2';

type Mode = 'login' | 'signup' | 'setup';

const TITLES: Record<Mode, string> = { login: 'Log in', signup: 'Create an account', setup: 'First run: create the admin account.' };

function isLocalHost() {
  const h = location.hostname;
  return /^(localhost|127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|\[?::1\]?$)/.test(h) || h.endsWith('.local');
}

export function AuthPage({ mode }: { mode: Mode }) {
  useTitle(undefined);
  const { signup, sso, passwordLogin } = useAppState();
  const [f, setF] = useState({ username: '', display_name: '', email: '', password: '', code: '' });
  const [step, setStep] = useState<'creds' | 'code'>('creds');
  const [error, setError] = useState(useParamOnce('sso_error'));
  // a QR code from another device opens /login?code=…
  const linkCode = useParamOnce('code');
  const [deviceCode, setDeviceCode] = useState<string | null>(mode === 'login' && linkCode ? linkCode : null);
  const ssoButtons = mode === 'login' ? sso : [];
  // with password sign-in turned off, the form stays available to administrators behind a link
  const [showForm, setShowForm] = useState(mode !== 'login' || passwordLogin);
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true); setError('');
    try {
      await api('POST', `/api/${mode}`, f);
      await loadStatus();
      navigate('/', true);
    } catch (ex) {
      const totp = ex instanceof ApiError && ex.data.totp_required;
      if (totp && step === 'creds') setStep('code');
      else setError(errorMessage(ex));
    } finally { setBusy(false); }
  }

  async function submitCode(e: FormEvent) {
    e.preventDefault();
    setBusy(true); setError('');
    try {
      await api('POST', '/api/login/code', { code: deviceCode });
      await loadStatus();
      navigate('/', true);
    } catch (ex) { setError(errorMessage(ex)); } finally { setBusy(false); }
  }

  const insecure = location.protocol === 'http:' && !isLocalHost();
  if (deviceCode !== null) {
    return (
      <div className={AUTH}>
        <div className={AUTH_CARD}>
          <Brand link={false} className={BRAND} />
          <p className={LEAD}>Sign in with a code from another device</p>
          <form className="flex flex-col gap-3" onSubmit={submitCode}>
            <Field label="Code" hint="On a signed-in device, go to Settings → Devices.">
              <Input
                code name="device-code" autoComplete="one-time-code" autoCapitalize="characters" spellCheck={false} placeholder="ABCD-EFGH" maxLength={12} required autoFocus
                value={deviceCode} onChange={(e) => setDeviceCode(e.target.value.toUpperCase())}
              />
            </Field>
            {error ? <div className={errorBox}>{error}</div> : null}
            <Button variant="primary" block type="submit" disabled={busy}>Sign in</Button>
          </form>
          <p className="mt-4 text-sm"><a href="#" onClick={(e) => { e.preventDefault(); setDeviceCode(null); setError(''); }}>← Sign in another way</a></p>
        </div>
      </div>
    );
  }
  return (
    <div className={AUTH}>
      <div className={AUTH_CARD}>
        <Brand link={false} className={BRAND} />
        <p className={LEAD}>{TITLES[mode]}</p>
        {insecure ? <p className={noticeSmall}>This connection isn’t secure (no HTTPS). Others on the network can see your password and files.</p> : null}
        {ssoButtons.length ? (
          <div className="flex flex-col gap-3">
            {ssoButtons.map((p) => <a key={p.id} className={buttonVariants({ block: true })} href={`/api/sso/${encodeURIComponent(p.id)}/start`}><LogIn />{`Continue with ${p.name}`}</a>)}
          </div>
        ) : null}
        {ssoButtons.length && showForm ? <div className="my-3 flex items-center gap-3 text-sm text-fg-3 before:h-px before:flex-1 before:bg-border after:h-px after:flex-1 after:bg-border">or</div> : null}
        {!showForm ? (
          <>
            {error ? <div className={cn(errorBox, 'mt-4')}>{error}</div> : null}
            <p className="mt-4 text-sm"><a href="#" onClick={(e) => { e.preventDefault(); setShowForm(true); }}>Administrator sign-in with a password</a></p>
          </>
        ) : (
          <form className="flex flex-col gap-3" onSubmit={submit}>
            {step === 'creds' ? (
              <div className="flex flex-col gap-3">
                <Field label={mode === 'login' ? 'Username or email' : 'Username'}>
                  <Input name="username" autoComplete="username" placeholder="Your username" required autoFocus value={f.username} onChange={set('username')} />
                </Field>
                {mode !== 'login' ? (
                  <>
                    <Field label="Display name"><Input name="display_name" autoComplete="name" placeholder="Optional" value={f.display_name} onChange={set('display_name')} /></Field>
                    <Field label="Email"><Input type="email" name="email" autoComplete="email" placeholder="Optional" value={f.email} onChange={set('email')} /></Field>
                  </>
                ) : null}
                <Field label="Password">
                  <Input type="password" name="password" required autoComplete={mode === 'login' ? 'current-password' : 'new-password'} value={f.password} onChange={set('password')} />
                </Field>
              </div>
            ) : (
              // second step, shown when the account has two-factor sign-in
              <div className="flex flex-col gap-3">
                <Field label="Code from your authenticator app" hint="Or use a recovery code.">
                  <Input name="code" autoComplete="one-time-code" inputMode="numeric" placeholder="123456" maxLength={12} autoFocus value={f.code} onChange={set('code')} />
                </Field>
                <a className="text-sm" href="#" onClick={(e) => { e.preventDefault(); setStep('creds'); setF({ ...f, code: '' }); setError(''); }}>← Use a different account</a>
              </div>
            )}
            {error ? <div className={errorBox}>{error}</div> : null}
            <Button variant="primary" block type="submit" disabled={busy}>{mode === 'login' ? 'Log in' : 'Create account'}</Button>
          </form>
        )}
        {mode === 'login' && step === 'creds' ? (
          <p className="mt-4 text-sm">
            <a href="#" className="inline-flex items-center gap-1.5" onClick={(e) => { e.preventDefault(); setDeviceCode(''); setError(''); }}>
              <MonitorSmartphone className="size-4" />Use a code from another device
            </a>
          </p>
        ) : null}
        {mode === 'login' && step === 'creds' && <Button className="mt-3" block disabled={busy} onClick={async()=>{
          setBusy(true);
          try { await passkey(); await loadStatus(); navigate('/'); } catch(e) { setError(errorMessage(e)); } finally {setBusy(false);}
        }}>Sign in with a passkey</Button>}
        {mode === 'login' && signup ? <p className="mt-4 text-sm text-fg-2">No account? <Link href="/signup">Sign up</Link></p> : null}
        {mode === 'signup' ? <p className="mt-4 text-sm text-fg-2">Have an account? <Link href="/login">Log in</Link></p> : null}
      </div>
    </div>
  );
}

export function ForcedPasswordPage() {
  useTitle('Set a new password');
  const [cur, setCur] = useState('');
  const [nw, setNw] = useState('');
  const [nw2, setNw2] = useState('');
  const [error, setError] = useState('');

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError('');
    if (nw !== nw2) return setError('The new passwords don’t match.');
    try {
      await api('POST', '/api/me/password', { current: cur, new: nw });
      await loadStatus();
      navigate('/', true);
    } catch (ex) { setError(errorMessage(ex)); }
  }

  return (
    <div className={AUTH}>
      <div className={AUTH_CARD}>
        <Brand link={false} className={BRAND} />
        <p className={LEAD}>Your password was reset. Choose a new one to continue.</p>
        <form className="flex flex-col gap-3" onSubmit={submit}>
          <Field label="Current (temporary) password"><Input type="password" autoComplete="current-password" required autoFocus value={cur} onChange={(e) => setCur(e.target.value)} /></Field>
          <Field label="New password"><Input type="password" autoComplete="new-password" required value={nw} onChange={(e) => setNw(e.target.value)} /></Field>
          <Field label="Repeat new password"><Input type="password" autoComplete="new-password" required value={nw2} onChange={(e) => setNw2(e.target.value)} /></Field>
          {error ? <div className={errorBox}>{error}</div> : null}
          <Button variant="primary" block type="submit">Save and continue</Button>
        </form>
        <p className="mt-4 text-sm"><a href="#" onClick={(e) => { e.preventDefault(); void logout(); }}>Log out</a></p>
      </div>
    </div>
  );
}
