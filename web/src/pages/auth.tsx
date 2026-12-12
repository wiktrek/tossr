import { useState, type FormEvent } from 'react';
import { Brand, Field, useTitle } from '@/components/common';
import { logout } from '@/components/shell';
import { api, ApiError, errorMessage } from '@/lib/api';
import { loadStatus } from '@/lib/query';
import { Link, navigate } from '@/lib/router';
import { useAppState } from '@/lib/store';

type Mode = 'login' | 'signup' | 'setup';

const TITLES: Record<Mode, string> = { login: 'Log in', signup: 'Create an account', setup: 'First run: create the admin account.' };

function isLocalHost() {
  const h = location.hostname;
  return /^(localhost|127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|\[?::1\]?$)/.test(h) || h.endsWith('.local');
}

export function AuthPage({ mode }: { mode: Mode }) {
  useTitle(undefined);
  const { signup } = useAppState();
  const [f, setF] = useState({ username: '', display_name: '', email: '', password: '', code: '' });
  const [step, setStep] = useState<'creds' | 'code'>('creds');
  const [error, setError] = useState('');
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

  const insecure = location.protocol === 'http:' && !isLocalHost();
  return (
    <div className="auth">
      <div className="card">
        <Brand link={false} />
        <p className="lead">{TITLES[mode]}</p>
        {insecure ? <p className="notice small">This connection isn't encrypted (no HTTPS). Your password and files can be read by others on the network.</p> : null}
        <form className="stack" onSubmit={submit}>
          {step === 'creds' ? (
            <div className="stack">
              <Field label={mode === 'login' ? 'Username or email' : 'Username'}>
                <input className="input" name="username" autoComplete="username" required autoFocus value={f.username} onChange={set('username')} />
              </Field>
              {mode !== 'login' ? (
                <>
                  <Field label="Display name"><input className="input" name="display_name" autoComplete="name" placeholder="Optional" value={f.display_name} onChange={set('display_name')} /></Field>
                  <Field label="Email"><input className="input" type="email" name="email" autoComplete="email" placeholder="Optional" value={f.email} onChange={set('email')} /></Field>
                </>
              ) : null}
              <Field label="Password">
                <input className="input" type="password" name="password" required autoComplete={mode === 'login' ? 'current-password' : 'new-password'} value={f.password} onChange={set('password')} />
              </Field>
            </div>
          ) : (
            // second step, shown when the account has two-factor sign-in
            <div className="stack">
              <Field label="Code from your authenticator app" hint="Lost your phone? Enter one of your recovery codes instead.">
                <input className="input" name="code" autoComplete="one-time-code" inputMode="numeric" placeholder="123456" maxLength={12} autoFocus value={f.code} onChange={set('code')} />
              </Field>
              <a className="small" href="#" onClick={(e) => { e.preventDefault(); setStep('creds'); setF({ ...f, code: '' }); setError(''); }}>← Use a different account</a>
            </div>
          )}
          {error ? <div className="error-box">{error}</div> : null}
          <button className="btn primary block" type="submit" disabled={busy}>{mode === 'login' ? 'Log in' : 'Create account'}</button>
        </form>
        {mode === 'login' && signup ? <p className="small muted" style={{ marginTop: 16 }}>No account? <Link href="/signup">Sign up</Link></p> : null}
        {mode === 'signup' ? <p className="small muted" style={{ marginTop: 16 }}>Have an account? <Link href="/login">Log in</Link></p> : null}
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
    <div className="auth">
      <div className="card">
        <Brand link={false} />
        <p className="lead">Your password was reset. Choose a new one to continue.</p>
        <form className="stack" onSubmit={submit}>
          <Field label="Current (temporary) password"><input className="input" type="password" autoComplete="current-password" required autoFocus value={cur} onChange={(e) => setCur(e.target.value)} /></Field>
          <Field label="New password"><input className="input" type="password" autoComplete="new-password" required value={nw} onChange={(e) => setNw(e.target.value)} /></Field>
          <Field label="Repeat new password"><input className="input" type="password" autoComplete="new-password" required value={nw2} onChange={(e) => setNw2(e.target.value)} /></Field>
          {error ? <div className="error-box">{error}</div> : null}
          <button className="btn primary block" type="submit">Save and continue</button>
        </form>
        <p className="small" style={{ marginTop: 16 }}><a href="#" onClick={(e) => { e.preventDefault(); void logout(); }}>Log out</a></p>
      </div>
    </div>
  );
}
