import { useQuery } from '@tanstack/react-query';
import { CheckCircle, Copy, ExternalLink, Folder as FolderI, Inbox, Mail, Pause, Pencil, Play, Plus, Trash2, X } from 'lucide-react';
import { useState } from 'react';
import {
  Badge, Check, copyText, Empty, fail, Field, FileThumb, FolderIcon, LinkBox, More, NO_PRIVACY, PrivacyChecks, SizeInput, toast, useTitle,
} from '@/components/common';
import { Button, REVEAL } from '@/components/ui/button';
import { Input, Select, Textarea } from '@/components/ui/input';
import { MenuButton } from '@/components/menu';
import { confirmDialog, openDialog, Modal } from '@/components/dialogs';
import { folderPath, pickFolder } from '@/components/folder-picker';
import { previewDialog } from '@/components/preview';
import { api } from '@/lib/api';
import { EXAMPLES, useExample } from '@/lib/examples';
import { fmtSize, timeAgo, timeLeft, toLocalInput } from '@/lib/format';
import { keys, queries, queryClient, refresh, refreshUsage } from '@/lib/query';
import { Link, navigate } from '@/lib/router';
import { baseURL, can } from '@/lib/store';
import type { Drop } from '@/lib/types';
import { actionsCell, card, clickableRow, grid2, hideSm, noticeSmall, pageHead, pageLoading, table } from '@/lib/styles';
import { cn } from '@/lib/utils';

export const dropUrl = (d: Pick<Drop, 'slug'>) => `${baseURL()}/d/${d.slug}`;

function DropStatus({ d }: { d: Drop }) {
  const now = Date.now() / 1000;
  if (!d.active) return <Badge>Paused</Badge>;
  if (d.expires_at && d.expires_at < now) return <Badge tone="danger">Expired</Badge>;
  if (d.max_submissions && d.submission_count >= d.max_submissions) return <Badge tone="warn">Limit reached</Badge>;
  if (d.max_total_size && d.bytes_received >= d.max_total_size) return <Badge tone="warn">Full</Badge>;
  return <Badge tone="ok">Open</Badge>;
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
  const newBtn = can('drops') ? <Button variant="primary" onClick={() => dropEditor(null)}><Plus />New drop</Button> : null;
  const head = <div className={pageHead}><h1 className="min-w-0 flex-1">Drops</h1>{list?.length ? newBtn : null}</div>;
  if (error) return <>{head}<div className={card}><Empty title="Couldn’t load drops"><p>{error.message}</p></Empty></div></>;
  if (!list) return head;
  if (!list.length) {
    return (
      <>
        {head}
        <div className={card}>
          <Empty title="No drops yet">
            <p>A link people can use to send you files. No account needed.</p>
            {newBtn}
          </Empty>
        </div>
      </>
    );
  }
  return (
    <>
      {head}
      <div className={card}>
        <table className={table}>
          <tbody>
            {list.map((d) => (
              <tr key={d.id} className={clickableRow} onClick={() => navigate(`/drops/${d.id}`)}
                onMouseEnter={() => { void queryClient.prefetchQuery(queries.drop(d.id)); }}>
                <td>
                  <div className="flex min-w-0 items-center gap-2.5">
                    <FolderIcon icon={Inbox} />
                    <div className="min-w-0">
                      <div className="flex items-center gap-2"><span className="truncate">{d.title}</span><DropStatus d={d} /></div>
                      <div className="truncate text-sm text-fg-3">{dropSummary(d)}</div>
                    </div>
                  </div>
                </td>
                <td className={actionsCell}>
                  <Button size="sm" className={REVEAL} onClick={(e) => { e.stopPropagation(); void copyText(dropUrl(d)); }}><Copy /><span className={hideSm}>Copy link</span></Button>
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
    brand: d.brand || '', tagIds: d.tag_ids || [],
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
  const { data: tags = [] } = useQuery(queries.tags());
  const exDrop = useExample(EXAMPLES.drop);
  const exTypes = useExample(EXAMPLES.types);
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
      <Field label="Display brand"><Input value={form.brand} onChange={val('brand')} placeholder="Organization or team" maxLength={120} /></Field>
      {can('organize') && tags.length > 0 && <Field label="Tag incoming files">
        <div className="flex flex-wrap gap-3">{tags.map(t => <Check key={t.id} label={t.name} checked={form.tagIds.includes(t.id)}
          onChange={v => set('tagIds')(v ? [...form.tagIds, t.id] : form.tagIds.filter(id => id !== t.id))} />)}</div>
      </Field>}
      <Field label="Title"><Input value={form.title} onChange={val('title')} placeholder={`e.g. ${exDrop}`} required maxLength={120} /></Field>
      <Field label="Description"><Textarea rows={2} placeholder="Message for uploaders (optional)" value={form.description} onChange={val('description')} /></Field>
      <More summary="Limits & options" open={!isNew}>
        <div className="mt-3 flex flex-col gap-3.5">
          <div className={grid2}>
            <Field label="Link">
              <div className="flex gap-1.5"><span className="flex items-center font-mono text-sm whitespace-nowrap text-fg-3">/d/</span>
                <Input className="flex-1" value={form.slug} onChange={val('slug')} placeholder="random" pattern="[a-z0-9][a-z0-9\-]{1,62}[a-z0-9]" />
              </div>
            </Field>
            <Field label="Save to">
              <Button type="button" block onClick={chooseFolder}><FolderI /><span className="min-w-0 flex-1 truncate text-left">{form.folderLabel}</span></Button>
            </Field>
            <Field label="Max file size"><SizeInput value={form.maxFile} onChange={set('maxFile')} /></Field>
            <Field label="Max files per upload"><Input type="number" min="0" placeholder="No limit" value={form.maxFiles} onChange={val('maxFiles')} /></Field>
            <Field label="Total size"><SizeInput value={form.maxTotal} onChange={set('maxTotal')} /></Field>
            <Field label="Max uploads"><Input type="number" min="0" placeholder="No limit" value={form.maxSubs} onChange={val('maxSubs')} /></Field>
            <Field label="Allowed types"><Input placeholder={`Any, e.g. ${exTypes}`} value={form.types} onChange={val('types')} /></Field>
            <Field label="Closes on"><Input type="datetime-local" value={form.expires} onChange={val('expires')} /></Field>
            <Field label="Password"><Input type="text" autoComplete="off" placeholder={d.has_password ? '•••••• (unchanged)' : 'None'} value={form.pw} onChange={val('pw')} /></Field>
            {d.has_password
              ? <div className="self-end pb-2"><Check label="Remove password" checked={form.clearPw} onChange={set('clearPw')} /></div>
              : <div />}
          </div>
          <div className="flex flex-wrap gap-x-5 gap-y-2">
            <Check label="Ask for name" checked={form.reqName} onChange={set('reqName')} />
            <Check label="Ask for email" checked={form.reqEmail} onChange={set('reqEmail')} />
            <Check label="Allow a message" checked={form.allowMsg} onChange={set('allowMsg')} />
            <Check label="Folder per upload" checked={form.subfolders} onChange={set('subfolders')} />
          </div>
        </div>
      </More>
      {open ? <p className={noticeSmall}>Anyone with this link can upload without limits. Set a size limit, closing date or password.</p> : null}
      <More summary="Privacy" open={!!(d.strip_metadata || d.random_names || d.hide_ip)}>
        <div className="mt-3"><PrivacyChecks value={form.privacy} onChange={set('privacy')} /></div>
      </More>
      {can('webhooks') || d.webhook_url ? (
        <More summary="Notifications" open={!!d.webhook_url}>
          <div className="mt-3 flex flex-col gap-3">
            <Field label="Webhook URL" hint="Notified when someone finishes uploading. Works with ntfy, Discord, Slack, Gotify or any JSON endpoint.">
              <div className="flex gap-1.5">
                <Input className="flex-1" type="url" placeholder="https://ntfy.sh/my-topic" value={form.hookUrl} onChange={val('hookUrl')} />
                <Select auto value={form.hookFmt} onChange={val('hookFmt')}>
                  {WEBHOOK_FORMATS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
                </Select>
                <Button type="button" disabled={testing} onClick={testHook}>Send test</Button>
              </div>
            </Field>
          </div>
        </More>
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
      brand: form.brand, tag_ids: form.tagIds,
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
  if (error) return <div className={card}><Empty title="Drop not found"><p>{error.message}</p></Empty></div>;
  if (!data) return <div className={pageLoading} />;
  const { drop: d, submissions } = data;
  const editable = can('drops');
  const reload = () => refresh(keys.drops);

  async function review(id: string, decision: string) {
    try { await api('PATCH', `/api/submissions/${id}`, { decision }); reload(); } catch (e) { fail(e); }
  }
  async function toggle() {
    try {
      await api('PUT', `/api/drops/${d.id}`, { ...d, active: !d.active, password: undefined });
      toast(d.active ? 'Paused' : 'Reopened'); reload();
    } catch (e) { fail(e); }
  }

  return (
    <>
      <div className={pageHead}>
        <div className="min-w-0 flex-1">
          <Link className="text-sm text-fg-3" href="/drops">← Drops</Link>
          <div className="mt-1 flex items-center gap-2"><h1 className="truncate">{d.title}</h1><DropStatus d={d} /></div>
        </div>
        {editable ? <Button onClick={toggle}>{d.active ? <><Pause />Pause</> : <><Play />Resume</>}</Button> : null}
        {editable ? <Button onClick={() => dropEditor(d)}><Pencil />Edit</Button> : null}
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
      <div className="flex flex-col gap-3.5">
        <div className={cn(card, 'flex flex-col gap-2 p-4')}>
          <LinkBox url={dropUrl(d)} name={d.slug} />
          <div className="text-sm text-fg-2">{dropSummary(d)}{d.folder_path ? ` · saved to ${d.folder_path.join(' / ')}` : ''}</div>
        </div>
        {submissions.length ? submissions.map((s) => (
          <div key={s.id} className={cn(card, 'flex flex-col gap-2 px-3.5 py-3')}>
            <div className="flex items-center gap-2">
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium">
                  {s.name || s.email || 'Anonymous'}
                  {s.name && s.email ? <span className="font-normal text-fg-2">{` · ${s.email}`}</span> : null}
                </div>
                <div className="text-sm text-fg-3">
                  {`${timeAgo(s.created_at)} · ${s.file_count} file${s.file_count !== 1 ? 's' : ''} · ${fmtSize(s.total_size)}`}
                  {s.status === 'pending' ? ' · incomplete' : ' · ' + (s.decision || 'Awaiting review')}
                </div>
              </div>
              <MenuButton items={() => [
                can('drops') && s.status === 'complete' && s.decision !== 'approved' && { icon: CheckCircle, label: 'Approve', action: () => review(s.id, 'approved') },
                can('drops') && s.status === 'complete' && s.decision !== 'rejected' && { icon: X, label: 'Reject and keep files', action: () => review(s.id, 'rejected') },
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
            {s.message ? <div className="border-l-2 border-border-strong py-0.5 pl-2.5 break-words whitespace-pre-wrap text-fg-2">{s.message}</div> : null}
            {s.files.length ? (
              <div className="flex flex-col">
                {s.files.map((f) => (
                  <a key={f.id} className="-mx-1.5 flex items-center gap-[9px] rounded-sm px-1.5 py-1 text-fg hover:bg-surface-2 hover:no-underline" href={`/api/files/${f.id}/download`} onClick={(e) => { e.preventDefault(); previewDialog(f, `/api/files/${f.id}/download`); }}>
                    <FileThumb file={f} /><span className="min-w-0 flex-1 truncate">{f.name}</span><span className="text-sm text-fg-3">{fmtSize(f.size)}</span>
                  </a>
                ))}
              </div>
            ) : null}
          </div>
        )) : <div className={card}><Empty title="Nothing received yet" /></div>}
      </div>
    </>
  );
}
