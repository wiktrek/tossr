import { useQuery } from '@tanstack/react-query';
import { Trash2 } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { Check, Empty, fail, Field, toast } from '@/components/common';
import { Button } from '@/components/ui/button';
import { Input, Select } from '@/components/ui/input';
import { grid2, pageLoading } from '@/lib/styles';
import { api } from '@/lib/api';
import { keys, loadStatus, queries, queryClient } from '@/lib/query';
import type { SSOProvider, SSOResponse, SSOSettings } from '@/lib/types';
import { Section } from './settings';

// Starting points for common identity providers; the admin fills in the rest.
const PRESETS: { label: string; p: Partial<SSOProvider> }[] = [
  { label: 'Google', p: { id: 'google', name: 'Google', issuer: 'https://accounts.google.com' } },
  { label: 'Microsoft', p: { id: 'microsoft', name: 'Microsoft', issuer: 'https://login.microsoftonline.com/TENANT-ID/v2.0' } },
  { label: 'Authentik', p: { id: 'authentik', name: 'Authentik', issuer: 'https://auth.example.com/application/o/tossr' } },
  { label: 'Keycloak', p: { id: 'keycloak', name: 'Keycloak', issuer: 'https://auth.example.com/realms/REALM' } },
  { label: 'Authelia', p: { id: 'authelia', name: 'Authelia', issuer: 'https://auth.example.com' } },
  { label: 'Other OpenID Connect provider', p: { id: 'sso', name: 'Single sign-on', issuer: '' } },
];

const blank: SSOProvider = { id: '', name: '', issuer: '', client_id: '', client_secret: '', scopes: '', auto_create: false, link_by_email: false, allowed_domains: '' };

function ProviderForm({ p, isNew, callback, onChange, onRemove }: {
  p: SSOProvider; isNew: boolean; callback: string; onChange: (p: SSOProvider) => void; onRemove: () => void;
}) {
  const set = <K extends keyof SSOProvider>(k: K) => (v: SSOProvider[K]) => onChange({ ...p, [k]: v });
  const text = (k: 'id' | 'name' | 'issuer' | 'client_id' | 'client_secret' | 'scopes' | 'allowed_domains') => (e: { target: { value: string } }) => set(k)(e.target.value);
  return (
    <Section title={p.name || 'New provider'} desc={<>Register this app at the provider with this redirect address:<br /><span className="font-mono text-sm">{callback.replace('{id}', p.id || 'ID')}</span></>}>
      <div className={grid2}>
        <Field label="Button text" hint="Shown as “Continue with …”"><Input required maxLength={40} value={p.name} onChange={text('name')} /></Field>
        <Field label="ID" hint={isNew ? 'Part of the redirect address; can’t be changed later.' : 'Can’t be changed: accounts are linked by it.'}>
          <Input code required pattern="[a-z0-9][a-z0-9\-]{0,31}" disabled={!isNew} value={p.id} onChange={text('id')} />
        </Field>
      </div>
      <Field label="Issuer URL" hint="The provider’s address; tossr reads /.well-known/openid-configuration from it.">
        <Input required type="url" placeholder="https://auth.example.com" value={p.issuer} onChange={text('issuer')} />
      </Field>
      <div className={grid2}>
        <Field label="Client ID"><Input required autoComplete="off" value={p.client_id} onChange={text('client_id')} /></Field>
        <Field label="Client secret">
          <Input type="password" autoComplete="new-password" placeholder={p.has_secret ? 'Saved, unchanged' : 'For public clients, leave empty'} value={p.client_secret || ''} onChange={text('client_secret')} />
        </Field>
        <Field label="Extra scopes" hint="Default: email profile"><Input placeholder="email profile" value={p.scopes} onChange={text('scopes')} /></Field>
        <Field label="Allowed email domains" hint="Only these may sign in. Empty: anyone the provider lets through.">
          <Input placeholder="example.com" value={p.allowed_domains} onChange={text('allowed_domains')} />
        </Field>
      </div>
      <Check label="Create an account on first sign-in" checked={p.auto_create} onChange={set('auto_create')} />
      <Check label="Sign in to the existing account with the same verified email" checked={p.link_by_email} onChange={set('link_by_email')} />
      <p className="text-sm text-fg-3">Only turn on matching by email for providers you trust to verify addresses: whoever controls an address there gets into the account with that email here.</p>
      <div><Button variant="danger" type="button" onClick={onRemove}><Trash2 />Remove provider</Button></div>
    </Section>
  );
}

function SSOForm({ data }: { data: SSOResponse }) {
  const saved = new Set(data.settings.providers.map((p) => p.id));
  const [s, setS] = useState<SSOSettings>(data.settings);
  const setProvider = (i: number, p: SSOProvider) => setS({ ...s, providers: s.providers.map((x, j) => (j === i ? p : x)) });
  const add = (p: Partial<SSOProvider>) => {
    let id = p.id || 'sso';
    for (let n = 2; s.providers.some((x) => x.id === id); n++) id = `${p.id}-${n}`;
    setS({ ...s, providers: [...s.providers, { ...blank, ...p, id }] });
  };

  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      const r = await api<SSOResponse>('PUT', '/api/admin/sso', s);
      queryClient.setQueryData(keys.adminSSO, r);
      await loadStatus();
      toast('Saved');
    } catch (ex) { fail(ex); }
  }

  return (
    <form onSubmit={submit}>
      {s.providers.length ? null : (
        <Section>
          <Empty title="No single sign-on yet">
            <p>Let people sign in with an account they already have at an OpenID Connect provider: Google, Microsoft, Authentik, Keycloak, Authelia and others.</p>
          </Empty>
        </Section>
      )}
      {s.providers.map((p, i) => (
        <ProviderForm
          key={i} p={p} isNew={!saved.has(p.id)} callback={data.callback_url}
          onChange={(np) => setProvider(i, np)} onRemove={() => setS({ ...s, providers: s.providers.filter((_, j) => j !== i) })}
        />
      ))}
      <Section>
        <Field label="Add provider">
          <Select auto value="" onChange={(e) => { const pr = PRESETS[+e.target.value]; if (pr) add(pr.p); }}>
            <option value="" disabled>Choose…</option>
            {PRESETS.map(({ label }, i) => <option key={label} value={i}>{label}</option>)}
          </Select>
        </Field>
      </Section>
      {s.providers.length ? (
        <Section title="Passwords" desc="Signing in with single sign-on skips two-factor codes set up here; the provider handles the second step.">
          <Check label="Only allow single sign-on (administrators can still use their password)" checked={s.disable_password_login} onChange={(v) => setS({ ...s, disable_password_login: v })} />
        </Section>
      ) : null}
      <Section><div><Button variant="primary" type="submit">Save single sign-on</Button></div></Section>
    </form>
  );
}

export function SSOView() {
  const q = useQuery(queries.adminSSO());
  if (q.error) return <Empty title="Couldn’t load single sign-on"><p>{q.error.message}</p></Empty>;
  if (!q.data) return <div className={pageLoading} />;
  return <SSOForm key={JSON.stringify(q.data.settings)} data={q.data} />;
}

