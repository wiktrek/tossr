import { useQuery } from '@tanstack/react-query';
import { Copy, ExternalLink, Folder as FolderI, Inbox, Mail, Pause, Pencil, Play, Plus, Trash2, X } from 'lucide-react';
import { useState } from 'react';
import {
  Check, copyText, Empty, fail, Field, FileThumb, FolderIcon, LinkBox, NO_PRIVACY, PrivacyChecks, SizeInput, toast, useTitle,
} from '@/components/common';
import { MenuButton } from '@/components/menu';
import { confirmDialog, openDialog, Modal } from '@/components/dialogs';
import { folderPath, pickFolder } from '@/components/folder-picker';
import { previewDialog } from '@/components/preview';
import { api } from '@/lib/api';
import { fmtSize, timeAgo, timeLeft, toLocalInput } from '@/lib/format';
import { keys, queries, queryClient, refresh, refreshUsage } from '@/lib/query';
import { Link, navigate } from '@/lib/router';
import { baseURL, can } from '@/lib/store';
import type { Drop } from '@/lib/types';

export const dropUrl = (d: Pick<Drop, 'slug'>) => `${baseURL()}/d/${d.slug}`;

function DropStatus({ d }: { d: Drop }) {
  const now = Date.now() / 1000;
  if (!d.active) return <span className="badge">Paused</span>;
  if (d.expires_at && d.expires_at < now) return <span className="badge danger">Expired</span>;
  if (d.max_submissions && d.submission_count >= d.max_submissions) return <span className="badge warn">Limit reached</span>;
  if (d.max_total_size && d.bytes_received >= d.max_total_size) return <span className="badge warn">Full</span>;
  return <span className="badge ok">Open</span>;
}

// short summary of a drop's limits
function dropSummary(d: Drop) {
  const p = [`${d.submission_count}${d.max_submissions ? '/' + d.max_submissions : ''} uploads`,
    `${fmtSize(d.bytes_received)}${d.max_total_size ? ' of ' + fmtSize(d.max_total_size) : ''}`];
  if (d.max_file_size) p.push(`≤ ${fmtSize(d.max_file_size)}/file`);
  if (d.allowed_types) p.push(d.allowed_types.split(',').join(' '));
  if (d.has_password) p.push('password');
  if (d.expires_at) p.push(timeLeft(d.expires_at));
  if (d.webhook_url) p.push('webhook');
  return p.join(' · ');
}

export function DropsPage() {
  useTitle('Drops');
  const { data: list, error } = useQuery(queries.drops());
  const newBtn = can('drops') ? <button className="btn primary" onClick={() => dropEditor(null)}><Plus />New drop</button> : null;
  const head = <div className="page-head"><h1 className="grow">Drops</h1>{list?.length ? newBtn : null}</div>;
  if (error) return <>{head}<div className="card"><Empty title="Couldn’t load drops"><p>{error.message}</p></Empty></div></>;
  if (!list) return head;
  if (!list.length) {
    return (
      <>
        {head}
        <div className="card">
          <Empty title="No drops yet">
            <p>A drop is a public upload link. People can send you files through it without an account, within limits you set.</p>
            {newBtn}
          </Empty>
        </div>
      </>
    );
  }
  return (
    <>
      {head}
      <div className="card">
        <table className="table">
          <tbody>
            {list.map((d) => (
              <tr key={d.id} className="clickable" onClick={() => navigate(`/drops/${d.id}`)}
                onMouseEnter={() => { void queryClient.prefetchQuery(queries.drop(d.id)); }}>
                <td>
                  <div className="fname">
                    <FolderIcon icon={Inbox} />
                    <div style={{ minWidth: 0 }}>
                      <div className="row" style={{ gap: 8 }}><span className="label">{d.title}</span><DropStatus d={d} /></div>
                      <div className="small faint ellipsis">{dropSummary(d)}</div>
                    </div>
                  </div>
                </td>
                <td className="actions">
                  <button className="btn sm" onClick={(e) => { e.stopPropagation(); void copyText(dropUrl(d)); }}><Copy /><span className="hide-sm">Copy link</span></button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

const WEBHOOK_FORMATS: [string, string][] = [['auto', 'Detect'], ['ntfy', 'ntfy'], ['discord', 'Discord'], ['slack', 'Slack'], ['gotify', 'Gotify'], ['json', 'JSON']];

const NEW_DROP = { title: '', description: '', slug: '', active: true, allow_message: true, subfolders: true, require_name: false, require_email: false } as Drop;

type Form = ReturnType<typeof initForm>;
function initForm(d: Drop) {
  return {
    title: d.title, description: d.description, slug: d.slug, folderId: d.folder_id || '',
    folderLabel: d.folder_id ? (d.folder_path || []).join(' / ') || 'Chosen folder' : 'Drops / <title>',
    maxFile: d.max_file_size || 0, maxTotal: d.max_total_size || 0,
    maxFiles: d.max_files ? String(d.max_files) : '', maxSubs: d.max_submissions ? String(d.max_submissions) : '',
    types: d.allowed_types || '', expires: d.expires_at ? toLocalInput(d.expires_at) : '',
    pw: '', clearPw: false,
    reqName: d.require_name, reqEmail: d.require_email, allowMsg: d.allow_message, subfolders: d.subfolders,
    privacy: { ...NO_PRIVACY, strip_metadata: !!d.strip_metadata, random_names: !!d.random_names, hide_ip: !!d.hide_ip },
    hookUrl: d.webhook_url || '', hookFmt: d.webhook_format || 'auto',
  };
}

function DropForm({ d, isNew, form, setForm }: { d: Drop; isNew: boolean; form: Form; setForm: (f: Form) => void }) {
  const set = <K extends keyof Form>(k: K) => (v: Form[K]) => setForm({ ...form, [k]: v });
  const val = <K extends keyof Form>(k: K) => (e: { target: { value: string } }) => setForm({ ...form, [k]: e.target.value });
  const [testing, setTesting] = useState(false);

  // a drop with no password, size limit or closing date is open to anyone forever
  const open = !form.pw && !(d.has_password && !form.clearPw) && !form.maxTotal && !form.expires;

  async function chooseFolder() {
    const id = await pickFolder('Save uploads to…', { current: form.folderId, action: 'Choose' }).catch(fail);
    if (id == null) return;
    const tree = await queryClient.fetchQuery(queries.tree());
    setForm({ ...form, folderId: id, folderLabel: folderPath(tree, id) });
  }

  async function testHook() {
    setTesting(true);
    try {
      const r = await api<{ format: string }>('POST', `/api/drops/${isNew ? 'new' : d.id}/webhook-test`, { url: form.hookUrl, format: form.hookFmt, title: form.title });
      toast(`Test sent (${WEBHOOK_FORMATS.find(([v]) => v === r.format)?.[1] ?? r.format})`);
    } catch (e) { fail(e); } finally { setTesting(false); }
  }

  return (
    <>
      <Field label="Title"><input className="input" value={form.title} onChange={val('title')} placeholder="e.g. Wedding photos" required maxLength={120} /></Field>
      <Field label="Description"><textarea className="input" rows={2} placeholder="Message for uploaders (optional)" value={form.description} onChange={val('description')} /></Field>
      <details className="more" open={!isNew}>
        <summary>Limits &amp; options</summary>
        <div className="stack" style={{ marginTop: 12, gap: 14 }}>
          <div className="grid2">
            <Field label="Link">
              <div className="inline-group"><span className="prefix">/d/</span>
                <input className="input" value={form.slug} onChange={val('slug')} placeholder="random" pattern="[a-z0-9][a-z0-9\-]{1,62}[a-z0-9]" />
              </div>
            </Field>
            <Field label="Save to">
              <button type="button" className="btn block" onClick={chooseFolder}><FolderI /><span className="grow ellipsis">{form.folderLabel}</span></button>
            </Field>
            <Field label="Max file size"><SizeInput value={form.maxFile} onChange={set('maxFile')} /></Field>
            <Field label="Max files per upload"><input className="input" type="number" min="0" placeholder="No limit" value={form.maxFiles} onChange={val('maxFiles')} /></Field>
            <Field label="Total size"><SizeInput value={form.maxTotal} onChange={set('maxTotal')} /></Field>
            <Field label="Max uploads"><input className="input" type="number" min="0" placeholder="No limit" value={form.maxSubs} onChange={val('maxSubs')} /></Field>
            <Field label="Allowed types"><input className="input" placeholder="Any, e.g. .pdf, image/*" value={form.types} onChange={val('types')} /></Field>
            <Field label="Closes on"><input className="input" type="datetime-local" value={form.expires} onChange={val('expires')} /></Field>
            <Field label="Password"><input className="input" type="text" autoComplete="off" placeholder={d.has_password ? '•••••• (unchanged)' : 'None'} value={form.pw} onChange={val('pw')} /></Field>
            {d.has_password
              ? <div style={{ alignSelf: 'end', paddingBottom: 8 }}><Check label="Remove password" checked={form.clearPw} onChange={set('clearPw')} /></div>
              : <div />}
          </div>
          <div className="checks">
            <Check label="Ask for name" checked={form.reqName} onChange={set('reqName')} />
            <Check label="Ask for email" checked={form.reqEmail} onChange={set('reqEmail')} />
            <Check label="Allow a message" checked={form.allowMsg} onChange={set('allowMsg')} />
            <Check label="Folder per upload" checked={form.subfolders} onChange={set('subfolders')} />
          </div>
        </div>
      </details>
      {open ? <p className="notice small">Anyone who finds this link can upload as much as they like, for as long as the drop is open. Consider setting a total size, a closing date or a password.</p> : null}
      <details className="more" open={!!(d.strip_metadata || d.random_names || d.hide_ip)}>
        <summary>Privacy</summary>
        <div style={{ marginTop: 12 }}><PrivacyChecks value={form.privacy} onChange={set('privacy')} /></div>
      </details>
      {can('webhooks') || d.webhook_url ? (
        <details className="more" open={!!d.webhook_url}>
          <summary>Notifications</summary>
          <div className="stack" style={{ marginTop: 12 }}>
            <Field label="Webhook URL" hint="Called when someone finishes sending files. ntfy, Discord, Slack and Gotify URLs are recognised; anything else receives JSON.">
              <div className="inline-group">
                <input className="input" type="url" placeholder="https://ntfy.sh/my-topic" value={form.hookUrl} onChange={val('hookUrl')} />
                <select className="input" style={{ width: 'auto' }} value={form.hookFmt} onChange={val('hookFmt')}>
                  {WEBHOOK_FORMATS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
                </select>
                <button className="btn" type="button" disabled={testing} onClick={testHook}>Send test</button>
              </div>
            </Field>
          </div>
        </details>
      ) : null}
    </>
  );
}

function DropEditor({ drop, close }: { drop: Drop | null; close: () => void }) {
  const isNew = !drop;
  const d = drop || NEW_DROP;
  const [form, setForm] = useState(() => initForm(d));
  async function save() {
    const payload: Record<string, unknown> = {
      title: form.title, description: form.description, slug: form.slug.trim().toLowerCase(), folder_id: form.folderId,
      max_file_size: form.maxFile, max_total_size: form.maxTotal,
      max_files: +form.maxFiles || 0, max_submissions: +form.maxSubs || 0, allowed_types: form.types,
      expires_at: form.expires ? Math.floor(new Date(form.expires).getTime() / 1000) : 0,
      require_name: form.reqName, require_email: form.reqEmail, allow_message: form.allowMsg, subfolders: form.subfolders, active: d.active,
      webhook_url: form.hookUrl.trim(), webhook_format: form.hookFmt, ...form.privacy,
    };
    if (form.pw) payload.password = form.pw;
    else if (form.clearPw) payload.password = '';
    const saved = isNew ? await api<Drop>('POST', '/api/drops', payload) : await api<Drop>('PUT', `/api/drops/${d.id}`, payload);
    refresh(keys.drops);
    if (isNew) { await copyText(dropUrl(saved), 'Drop link'); navigate(`/drops/${saved.id}`); }
  }
  return (
    <Modal
      title={isNew ? 'New drop' : 'Edit drop'} size="wide" close={close}
      actions={[{ label: 'Cancel' }, { label: isNew ? 'Create' : 'Save', primary: true, submit: true, onClick: save }]}
    >
      <DropForm d={d} isNew={isNew} form={form} setForm={setForm} />
    </Modal>
  );
}

const dropEditor = (d: Drop | null) => openDialog((close) => <DropEditor drop={d} close={close} />);

export function DropDetailPage({ id }: { id: string }) {
  const { data, error } = useQuery(queries.drop(id));
  useTitle(data?.drop.title);
  if (error) return <div className="card"><Empty title="Drop not found"><p>{error.message}</p></Empty></div>;
  if (!data) return <div className="page-loading" />;
  const { drop: d, submissions } = data;
  const editable = can('drops');
  const reload = () => refresh(keys.drops);

  async function toggle() {
    try {
      await api('PUT', `/api/drops/${d.id}`, { ...d, active: !d.active, password: undefined });
      toast(d.active ? 'Paused' : 'Reopened'); reload();
    } catch (e) { fail(e); }
  }

  return (
    <>
      <div className="page-head">
        <div className="grow" style={{ minWidth: 0 }}>
          <Link className="back" href="/drops">← Drops</Link>
          <div className="row" style={{ marginTop: 4 }}><h1 className="ellipsis">{d.title}</h1><DropStatus d={d} /></div>
        </div>
        {editable ? <button className="btn" onClick={toggle}>{d.active ? <><Pause />Pause</> : <><Play />Resume</>}</button> : null}
        {editable ? <button className="btn" onClick={() => dropEditor(d)}><Pencil />Edit</button> : null}
        <MenuButton items={() => [
          { icon: ExternalLink, label: 'Open upload page', action: () => window.open(dropUrl(d), '_blank') },
          d.folder_id ? { icon: FolderI, label: 'Open folder', action: () => navigate(`/folder/${d.folder_id}`) } : null,
          '-',
          {
            icon: Trash2, label: 'Delete drop', danger: true,
            action: async () => {
              if (!(await confirmDialog('Delete this drop?', 'The link stops working. Received files are kept.'))) return;
              try { await api('DELETE', `/api/drops/${d.id}`); toast('Drop deleted'); reload(); navigate('/drops'); } catch (e) { fail(e); }
            },
          },
        ]} />
      </div>
      <div className="stack" style={{ gap: 14 }}>
        <div className="card pad stack" style={{ gap: 8 }}>
          <LinkBox url={dropUrl(d)} name={d.slug} />
          <div className="small muted">{dropSummary(d)}{d.folder_path ? ` · saved to ${d.folder_path.join(' / ')}` : ''}</div>
        </div>
        {submissions.length ? submissions.map((s) => (
          <div key={s.id} className="card sub">
            <div className="row">
              <div className="grow" style={{ minWidth: 0 }}>
                <div className="ellipsis" style={{ fontWeight: 500 }}>
                  {s.name || s.email || 'Anonymous'}
                  {s.name && s.email ? <span className="muted" style={{ fontWeight: 400 }}>{` · ${s.email}`}</span> : null}
                </div>
                <div className="small faint">
                  {`${timeAgo(s.created_at)} · ${s.file_count} file${s.file_count !== 1 ? 's' : ''} · ${fmtSize(s.total_size)}`}
                  {s.status === 'pending' ? ' · incomplete' : ''}
                </div>
              </div>
              <MenuButton items={() => [
                s.folder_id ? { icon: FolderI, label: 'Open folder', action: () => navigate(`/folder/${s.folder_id}`) } : null,
                s.email ? { icon: Mail, label: 'Copy email', action: () => copyText(s.email!, 'Email') } : null,
                '-',
                { icon: X, label: 'Remove from list', action: async () => { try { await api('DELETE', `/api/submissions/${s.id}`); reload(); } catch (e) { fail(e); } } },
                can('delete') && {
                  icon: Trash2, label: 'Delete with files', danger: true,
                  action: async () => {
                    if (!(await confirmDialog('Delete this upload and its files?', 'The files are permanently deleted.'))) return;
                    try { await api('DELETE', `/api/submissions/${s.id}?files=1`); reload(); refresh(['folder']); void refreshUsage(); } catch (e) { fail(e); }
                  },
                },
              ]} />
            </div>
            {s.message ? <div className="msg">{s.message}</div> : null}
            {s.files.length ? (
              <div className="flist">
                {s.files.map((f) => (
                  <a key={f.id} href={`/api/files/${f.id}/download`} onClick={(e) => { e.preventDefault(); previewDialog(f, `/api/files/${f.id}/download`); }}>
                    <FileThumb file={f} /><span className="grow ellipsis">{f.name}</span><span className="small faint">{fmtSize(f.size)}</span>
                  </a>
                ))}
              </div>
            ) : null}
          </div>
        )) : <div className="card"><Empty title="Nothing received yet"><p>Uploads sent through this link will appear here.</p></Empty></div>}
      </div>
    </>
  );
}
