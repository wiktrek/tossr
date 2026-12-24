import {
  Archive, Code, Copy, File, FileText, Folder, Image, Music, QrCode, Search, Shield, Video, type LucideIcon,
} from 'lucide-react';
import { memo, useEffect, useState, type ReactNode, type SyntheticEvent } from 'react';
import { toast } from 'sonner';
import { errorMessage } from '@/lib/api';
import { capitalize, fileKind, type FileKind } from '@/lib/format';
import type { FileItem, Privacy } from '@/lib/types';
import { useAppState } from '@/lib/store';
import { cn } from '@/lib/utils';
import { Button, buttonVariants, REVEAL } from './ui/button';
import { Input, Select } from './ui/input';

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

const ICON_BOX = 'inline-grid flex-none place-items-center';

// `className` sets the colour; type icons are faint by default
export function FileIcon({ name, mime, className = 'text-fg-3' }: { name: string; mime?: string; className?: string }) {
  const Ic = KIND_ICONS[fileKind(name, mime)];
  return <span className={cn(ICON_BOX, className)}><Ic /></span>;
}

export const FolderIcon = ({ icon: Ic = Folder }: { icon?: LucideIcon }) => <span className={cn(ICON_BOX, 'text-brand')}><Ic /></span>;

// an icon in front of a row, in the faint colour unless told otherwise
export const RowIcon = ({ icon: Ic, className = 'text-fg-3' }: { icon: LucideIcon; className?: string }) => <span className={cn(ICON_BOX, className)}><Ic /></span>;

// Keep distant thumbnails out of the request queue. Observe once per image,
// keeping it loaded when the user scrolls back. Older browsers use native lazy loading.
let thumbnails: IntersectionObserver | undefined;
function observeThumb(img: HTMLImageElement) {
  if (typeof IntersectionObserver === 'undefined') {
    img.src = img.dataset.src!;
    return;
  }
  thumbnails ??= new IntersectionObserver((entries, observer) => {
    for (const entry of entries) {
      if (!entry.isIntersecting) continue;
      const image = entry.target as HTMLImageElement;
      observer.unobserve(image);
      if (image.isConnected && !image.hasAttribute('src')) image.src = image.dataset.src!;
    }
  }, { rootMargin: '600px' });
  thumbnails.observe(img);
  return () => thumbnails?.unobserve(img);
}

// small square preview: the thumbnail when there is one, else the type icon
export const FileThumb = memo(function FileThumb({ file, url }: { file: Pick<FileItem, 'id' | 'name' | 'mime' | 'thumb'>; url?: string }) {
  const [broken, setBroken] = useState(false);
  const src = url || `/api/files/${file.id}/thumb`;
  if (!file.thumb || broken) return <FileIcon name={file.name} mime={file.mime} />;
  return (
    <img
      className="size-7 flex-none rounded-xs bg-surface-2 object-cover" key={src} ref={observeThumb} data-src={src}
      alt="" loading="lazy" decoding="async" onError={() => setBroken(true)}
    />
  );
});

export function Field({ label, hint, children, className }: { label: ReactNode; hint?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <label className={cn('flex flex-col gap-1', className)}>
      <span className="text-md text-fg-2">{label}</span>
      {children}
      {hint ? <span className="text-xs text-fg-3">{hint}</span> : null}
    </label>
  );
}

export function Check({ label, checked, onChange, name }: { label: ReactNode; checked: boolean; onChange: (v: boolean) => void; name?: string }) {
  return (
    <label className="flex cursor-pointer items-start gap-2">
      <input className="mt-0.5" type="checkbox" name={name} checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>{label}</span>
    </label>
  );
}

export function Empty({ title, children, className = 'px-5 py-10' }: { title?: ReactNode; children?: ReactNode; className?: string }) {
  return (
    <div className={cn('text-center text-fg-2 [&_p]:mx-auto [&_p]:max-w-[420px] [&_p]:text-fg-3 [&>button]:mt-3.5', className)}>
      {title ? <h2 className="mb-1 text-base text-fg">{title}</h2> : null}
      {children}
    </div>
  );
}

// status labels: plain text with a leading dot
const BADGE_TONES = {
  default: 'text-fg-2',
  ok: 'text-ok',
  warn: 'text-warn',
  danger: 'text-danger',
};

export function Badge({ tone = 'default', className, children }: { tone?: keyof typeof BADGE_TONES; className?: string; children: ReactNode }) {
  return (
    <span className={cn(
      'inline-flex items-center gap-[5px] text-xs font-medium whitespace-nowrap',
      "before:size-1.5 before:rounded-full before:bg-current before:opacity-70 before:content-['']",
      BADGE_TONES[tone], className,
    )}>
      {children}
    </span>
  );
}

// a small outlined label, e.g. "default" or "2FA"
export function Tag({ title, children }: { title?: string; children: ReactNode }) {
  return <span className="inline-flex rounded-xs border border-border-strong px-[5px] text-2xs leading-[17px] font-medium whitespace-nowrap text-fg-3" title={title}>{children}</span>;
}

// headline numbers above a list: put Stat items in a card with STATS
export const STATS = 'flex flex-wrap gap-x-7 gap-y-1.5 px-4 py-3';

export function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <div className="text-xs text-fg-3">{label}</div>
      <div className="text-lg font-semibold [&_small]:text-sm [&_small]:font-normal [&_small]:text-fg-3">{children}</div>
    </div>
  );
}

// a thin usage bar that turns amber, then red, as it fills
export function Meter({ pct, warn = true, className }: { pct: number; warn?: boolean; className?: string }) {
  const fill = !warn ? 'bg-fg-2' : pct > 95 ? 'bg-danger' : pct > 80 ? 'bg-warn' : 'bg-fg-2';
  return (
    <div className={cn('h-1 overflow-hidden rounded-[2px] bg-surface-3', className)}>
      <div className={cn('h-full', fill)} style={{ width: `${pct}%` }} />
    </div>
  );
}

// upload progress; `className` places it, `fill` colours the bar
export function Progress({ pct, className = 'h-0.5', fill = 'bg-brand' }: { pct: number; className?: string; fill?: string }) {
  return (
    <div className={cn('overflow-hidden bg-surface-3', className)}>
      <div className={cn('h-full transition-[width] duration-200', fill)} style={{ width: `${pct}%` }} />
    </div>
  );
}

// a collapsible group of extra options
export function More({ summary, open, onToggle, children }: { summary: ReactNode; open?: boolean; onToggle?: (open: boolean) => void; children: ReactNode }) {
  return (
    <details className="group/more" open={open} onToggle={onToggle && ((e: SyntheticEvent<HTMLDetailsElement>) => onToggle(e.currentTarget.open))}>
      <summary className={cn(
        'inline-flex cursor-pointer list-none items-center gap-1.5 text-fg-2 select-none hover:text-fg [&::-webkit-details-marker]:hidden',
        "before:inline-block before:text-lg before:leading-none before:content-['›'] group-open/more:before:rotate-90",
      )}>
        {summary}
      </summary>
      {children}
    </details>
  );
}

// a row of radio buttons drawn as joined toggle buttons
export function Segmented<T extends string>({ name, value, options, onChange, iconOnly = false }: {
  name: string; value: T; options: readonly (readonly [T, LucideIcon, string])[]; onChange: (v: T) => void; iconOnly?: boolean;
}) {
  return (
    <div className="inline-flex self-start overflow-hidden rounded-sm border border-border-strong">
      {options.map(([v, Ic, label], i) => (
        <label key={v} className="cursor-pointer" title={iconOnly ? label : undefined}>
          <input className="peer pointer-events-none absolute opacity-0" type="radio" name={name} value={v} checked={v === value} onChange={() => onChange(v)} />
          <span className={cn(
            'flex items-center gap-1.5 py-[5px] text-fg-2',
            'peer-checked:bg-select peer-checked:font-medium peer-checked:text-fg peer-disabled:cursor-not-allowed peer-disabled:opacity-70',
            'peer-focus-visible:outline-2 peer-focus-visible:-outline-offset-2 peer-focus-visible:outline-focus',
            iconOnly ? 'px-2' : 'px-3', i > 0 && 'border-l border-border-strong',
          )}>
            <Ic />{iconOnly ? <span className="sr-only">{label}</span> : label}
          </span>
        </label>
      ))}
    </div>
  );
}

// a text box with a search icon; `className` sets its width
export function SearchInput({ value, onChange, placeholder, className }: { value: string; onChange: (v: string) => void; placeholder: string; className?: string }) {
  return (
    <div className={cn('relative', className)}>
      <Search className="absolute top-2 left-[9px] size-[15px] text-fg-3" />
      <Input icon type="search" placeholder={placeholder} aria-label={placeholder} value={value} onChange={(e) => onChange(e.target.value)} />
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
    <div className="flex gap-1.5">
      <Input className="flex-1" type="number" min="0" step="any" value={num} placeholder={placeholder} onChange={(e) => setNum(e.target.value)} />
      <Select auto value={unit} onChange={(e) => setUnit(e.target.value)}>
        <option value="MB">MB</option>
        <option value="GB">GB</option>
      </Select>
    </div>
  );
}

// ---- links and QR codes

export function LinkBox({ url, name }: { url: string; name: string }) {
  return (
    <div className="flex gap-1.5">
      <Input code className="flex-1" value={url} readOnly data-select="no" onClick={(e) => e.currentTarget.select()} />
      <Button type="button" onClick={() => copyText(url)}><Copy />Copy</Button>
      <QrButton url={url} name={name} />
    </div>
  );
}

// `reveal`: in a table row, shown on hover like the other row actions
export function QrButton({ url, name, ghost = false, reveal = false }: { url: string; name: string; ghost?: boolean; reveal?: boolean }) {
  return (
    <button
      className={buttonVariants({ ...(ghost ? { variant: 'ghost', size: 'icon-sm' } : { size: 'icon' }), className: reveal ? REVEAL : undefined })} type="button" title="QR code" aria-label="QR code"
      onClick={() => { void import('./qr-dialog').then((m) => m.qrDialog(url, name)); }}
    >
      <QrCode />
    </button>
  );
}

// ---- privacy

export const METADATA_NOTE = 'Works for JPEG, PNG and WebP. Other files are left as they are.';

export const NO_PRIVACY: Required<Privacy> = { strip_metadata: false, random_names: false, hide_ip: false };

// the three privacy options for uploads from other people
export function PrivacyChecks({ value, onChange }: { value: Required<Privacy>; onChange: (p: Required<Privacy>) => void }) {
  const set = (k: keyof Privacy) => (v: boolean) => onChange({ ...value, [k]: v });
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-col gap-2">
        <Check label="Remove location and camera details from photos" checked={value.strip_metadata} onChange={set('strip_metadata')} />
        <Check label="Replace file names with random ones" checked={value.random_names} onChange={set('random_names')} />
        <Check label="Don't record senders' IP address or device" checked={value.hide_ip} onChange={set('hide_ip')} />
      </div>
      <p className="text-sm text-fg-3">{METADATA_NOTE}</p>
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
  return <p className="mt-2.5 flex items-center gap-1.5 text-sm text-fg-2"><Shield className="size-3.5" />{capitalize(parts.join(', '))}.</p>;
}

// text with `code` spans
export function RichText({ text }: { text: string }) {
  return <>{text.split('`').map((part, i) => (i % 2 ? <code key={i} className="rounded-sm bg-surface-2 px-1 py-px text-xs">{part}</code> : part))}</>;
}

export function useTitle(title: string | undefined) {
  const { appName } = useAppState();
  useEffect(() => { document.title = title ? `${title} · ${appName}` : appName; }, [title, appName]);
}

// `className` sets the spacing and size, which differ per page
export function Brand({ link = true, className = 'pb-[18px] text-lg' }: { link?: boolean; className?: string }) {
  const { appName } = useAppState();
  const cls = cn('flex items-center font-[650] text-fg hover:no-underline', className);
  return link ? <a className={cls} href="/">{appName}</a> : <div className={cls}>{appName}</div>;
}
