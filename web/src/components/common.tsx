import {
  Archive, Code, Copy, File, FileText, Folder, Image, Music, QrCode, Shield, Video, type LucideIcon,
} from 'lucide-react';
import { useEffect, useState, type CSSProperties, type ReactNode } from 'react';
import { toast } from 'sonner';
import { errorMessage } from '@/lib/api';
import { capitalize, fileKind, type FileKind } from '@/lib/format';
import type { FileItem, Privacy } from '@/lib/types';
import { useAppState } from '@/lib/store';
import { cn } from '@/lib/utils';

// ---- toasts

export { toast };
export const fail = (e: unknown) => { toast.error(errorMessage(e)); };

export async function copyText(text: string, what = 'Link') {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const ta = document.createElement('textarea');
    ta.value = text;
    Object.assign(ta.style, { position: 'fixed', opacity: '0' });
    document.body.append(ta); ta.select(); document.execCommand('copy'); ta.remove();
  }
  toast(`${what} copied`);
}

// ---- small pieces

const KIND_ICONS: Record<FileKind, LucideIcon> = {
  image: Image, video: Video, audio: Music, archive: Archive, doc: FileText, code: Code, file: File,
};

export function FileIcon({ name, mime }: { name: string; mime?: string }) {
  const k = fileKind(name, mime);
  const Ic = KIND_ICONS[k];
  return <span className={`ficon ${k}`}><Ic /></span>;
}

export const FolderIcon = ({ icon: Ic = Folder }: { icon?: LucideIcon }) => <span className="ficon folder"><Ic /></span>;

// small square preview: the thumbnail when there is one, else the type icon
export function FileThumb({ file, url }: { file: Pick<FileItem, 'id' | 'name' | 'mime' | 'thumb'>; url?: string }) {
  const [broken, setBroken] = useState(false);
  if (!file.thumb || broken) return <FileIcon name={file.name} mime={file.mime} />;
  return <img className="thumb" src={url || `/api/files/${file.id}/thumb`} alt="" loading="lazy" decoding="async" onError={() => setBroken(true)} />;
}

export function Field({ label, hint, children, className, style }: { label: ReactNode; hint?: ReactNode; children: ReactNode; className?: string; style?: CSSProperties }) {
  return (
    <label className={cn('field', className)} style={style}>
      <span>{label}</span>
      {children}
      {hint ? <span className="hint">{hint}</span> : null}
    </label>
  );
}

export function Check({ label, checked, onChange, name }: { label: ReactNode; checked: boolean; onChange: (v: boolean) => void; name?: string }) {
  return (
    <label className="check">
      <input type="checkbox" name={name} checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>{label}</span>
    </label>
  );
}

export function Empty({ title, children, style }: { title?: ReactNode; children?: ReactNode; style?: CSSProperties }) {
  return (
    <div className="empty" style={style}>
      {title ? <h2>{title}</h2> : null}
      {children}
    </div>
  );
}

// number + MB/GB; reports bytes (0 = no limit)
export function SizeInput({ value, onChange, placeholder = 'No limit' }: { value?: number; onChange: (bytes: number) => void; placeholder?: string }) {
  const [init] = useState(() => {
    const b = value || 0;
    if (b <= 0) return { unit: 'MB', num: '' };
    if (b % (1 << 30) === 0) return { unit: 'GB', num: String(b / (1 << 30)) };
    return { unit: 'MB', num: String(Math.round((b / (1 << 20)) * 100) / 100) };
  });
  const [num, setNum] = useState(init.num);
  const [unit, setUnit] = useState(init.unit);
  useEffect(() => {
    const n = parseFloat(num);
    onChange(!n || n <= 0 ? 0 : Math.round(n * (unit === 'GB' ? 1 << 30 : 1 << 20)));
  }, [num, unit]);
  return (
    <div className="inline-group">
      <input className="input" type="number" min="0" step="any" value={num} placeholder={placeholder} onChange={(e) => setNum(e.target.value)} />
      <select className="input" value={unit} onChange={(e) => setUnit(e.target.value)}>
        <option value="MB">MB</option>
        <option value="GB">GB</option>
      </select>
    </div>
  );
}

// ---- links and QR codes

export function LinkBox({ url, name }: { url: string; name: string }) {
  return (
    <div className="linkbox">
      <input className="input" value={url} readOnly data-select="no" onClick={(e) => e.currentTarget.select()} />
      <button className="btn" type="button" onClick={() => copyText(url)}><Copy />Copy</button>
      <QrButton url={url} name={name} />
    </div>
  );
}

export function QrButton({ url, name, className = 'btn icon' }: { url: string; name: string; className?: string }) {
  return (
    <button
      className={className} type="button" title="QR code" aria-label="QR code"
      onClick={() => { void import('./qr-dialog').then((m) => m.qrDialog(url, name)); }}
    >
      <QrCode />
    </button>
  );
}

// ---- privacy

export const METADATA_NOTE = 'Photos (JPEG, PNG, WebP) lose their location, camera and author details. Other files, such as PDFs, documents, videos and iPhone HEIC photos, are kept as they are and can still contain names or locations.';

export const NO_PRIVACY: Required<Privacy> = { strip_metadata: false, random_names: false, hide_ip: false };

// the three privacy options for uploads from other people
export function PrivacyChecks({ value, onChange }: { value: Required<Privacy>; onChange: (p: Required<Privacy>) => void }) {
  const set = (k: keyof Privacy) => (v: boolean) => onChange({ ...value, [k]: v });
  return (
    <div className="stack" style={{ gap: 8 }}>
      <div className="checks col">
        <Check label="Remove location and camera details from photos" checked={value.strip_metadata} onChange={set('strip_metadata')} />
        <Check label="Replace file names with random ones" checked={value.random_names} onChange={set('random_names')} />
        <Check label="Don't record senders' IP address or device" checked={value.hide_ip} onChange={set('hide_ip')} />
      </div>
      <p className="small faint">{METADATA_NOTE}</p>
    </div>
  );
}

// what a sender is told about how their upload is handled
export function PrivacyNote({ privacy }: { privacy?: Privacy | null }) {
  if (!privacy) return null;
  const parts: string[] = [];
  if (privacy.strip_metadata) parts.push('location and camera details are removed from photos');
  if (privacy.random_names) parts.push('file names are replaced');
  if (privacy.hide_ip) parts.push('your IP address is not recorded');
  if (!parts.length) return null;
  return <p className="small muted privacy-note"><Shield />{capitalize(parts.join(', '))}.</p>;
}

// text with `code` spans
export function RichText({ text }: { text: string }) {
  return <>{text.split('`').map((part, i) => (i % 2 ? <code key={i}>{part}</code> : part))}</>;
}

export function useTitle(title: string | undefined) {
  const { appName } = useAppState();
  useEffect(() => { document.title = title ? `${title} · ${appName}` : appName; }, [title, appName]);
}

export function Brand({ link = true }: { link?: boolean }) {
  const { appName } = useAppState();
  return link ? <a className="brand" href="/">{appName}</a> : <div className="brand">{appName}</div>;
}
