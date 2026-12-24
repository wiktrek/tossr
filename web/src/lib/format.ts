export function fmtSize(n: number | null | undefined): string {
  if (n == null) return '';
  if (n < 1024) return `${n} B`;
  const u = ['KB', 'MB', 'GB', 'TB'];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
  return `${n >= 100 ? Math.round(n) : n.toFixed(1).replace(/\.0$/, '')} ${u[i]}`;
}

const dateOptions = { year: 'numeric', month: 'short', day: 'numeric' } as const;
let dateOnly: Intl.DateTimeFormat | undefined;
let dateTime: Intl.DateTimeFormat | undefined;

export function fmtDate(ts: number | null | undefined, withTime = true): string {
  if (!ts) return '';
  const date = new Date(ts * 1000);
  if (Number.isNaN(date.getTime())) return date.toString();
  const formatter = withTime
    ? (dateTime ??= new Intl.DateTimeFormat(undefined, { ...dateOptions, hour: '2-digit', minute: '2-digit' }))
    : (dateOnly ??= new Intl.DateTimeFormat(undefined, dateOptions));
  return formatter.format(date);
}

export function timeAgo(ts: number): string {
  const s = Math.floor(Date.now() / 1000 - ts);
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  if (s < 86400 * 7) return `${Math.floor(s / 86400)} d ago`;
  return fmtDate(ts, false);
}

export function timeLeft(ts: number): string {
  const s = ts - Math.floor(Date.now() / 1000);
  if (s <= 0) return 'expired';
  if (s < 3600) return `${Math.ceil(s / 60)} min left`;
  if (s < 86400) return `${Math.ceil(s / 3600)} h left`;
  return `${Math.ceil(s / 86400)} days left`;
}

export const plural = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`;

export type FileKind = 'image' | 'video' | 'audio' | 'archive' | 'doc' | 'code' | 'file';

const EXT: [FileKind, string[]][] = [
  ['image', ['jpg', 'jpeg', 'png', 'gif', 'webp', 'avif', 'heic', 'svg', 'bmp']],
  ['video', ['mp4', 'mov', 'mkv', 'webm', 'avi']],
  ['audio', ['mp3', 'wav', 'flac', 'ogg', 'm4a', 'opus']],
  ['archive', ['zip', 'rar', '7z', 'tar', 'gz', 'xz', 'bz2', 'zst']],
  ['doc', ['pdf', 'doc', 'docx', 'odt', 'txt', 'md', 'rtf', 'xls', 'xlsx', 'ods', 'csv', 'ppt', 'pptx', 'odp', 'epub']],
  ['code', ['js', 'ts', 'go', 'py', 'rs', 'c', 'h', 'cpp', 'java', 'json', 'yml', 'yaml', 'toml', 'html', 'css', 'sh', 'sql', 'xml']],
];

export function fileKind(name: string, mime = ''): FileKind {
  const ext = (name.split('.').pop() || '').toLowerCase();
  for (const [kind, exts] of EXT) {
    if ((kind === 'image' || kind === 'video' || kind === 'audio') && mime.startsWith(kind + '/')) return kind;
    if (exts.includes(ext)) return kind;
  }
  return 'file';
}

type PreviewKind = 'zip' | 'image' | 'video' | 'audio' | 'pdf' | 'text';

export function previewKind(f: { name: string; mime?: string }): PreviewKind | null {
  if (f.name.toLowerCase().endsWith('.zip')) return 'zip';
  const m = f.mime || '';
  if (m === 'image/svg+xml') return null;
  if (m.startsWith('image/')) return 'image';
  if (m.startsWith('video/')) return 'video';
  if (m.startsWith('audio/')) return 'audio';
  if (m === 'application/pdf') return 'pdf';
  if (m.startsWith('text/') || m === 'application/json' || fileKind(f.name) === 'code') return 'text';
  return null;
}

export function describeUA(ua = ''): string {
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome'
    : /Safari\//.test(ua) ? 'Safari' : /curl|Go-http|python/i.test(ua) ? 'Script / API' : 'Browser';
  const os = /iPhone|iPad/.test(ua) ? 'iOS' : /Android/.test(ua) ? 'Android' : /Windows/.test(ua) ? 'Windows'
    : /Mac OS/.test(ua) ? 'macOS' : /Linux/.test(ua) ? 'Linux' : '';
  return os ? `${browser} on ${os}` : browser;
}

export const capitalize = (s: string) => (s ? s[0].toUpperCase() + s.slice(1) : s);

// unix seconds <-> value of an <input type="datetime-local">
export function toLocalInput(ts: number): string {
  const t = new Date(ts * 1000);
  t.setMinutes(t.getMinutes() - t.getTimezoneOffset());
  return t.toISOString().slice(0, 16);
}
