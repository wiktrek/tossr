import { ApiError } from './api';
import type { FileItem, UploadSlot } from './types';

export interface PickedFile {
  file: File;
  path: string; // relative path inside a dropped/picked folder, '' for loose files
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

interface ChunkResult { received: number; done?: boolean; file?: FileItem }

function putChunk(url: string, token: string, blob: Blob, onProgress: (n: number) => void): Promise<ChunkResult> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest();
    x.open('PUT', url);
    x.setRequestHeader('X-Tossr', '1');
    x.setRequestHeader('X-Upload-Token', token);
    x.setRequestHeader('Content-Type', 'application/octet-stream');
    x.upload.onprogress = (e) => onProgress(e.loaded);
    x.onload = () => {
      let data: any = {};
      try { data = JSON.parse(x.responseText); } catch { /* empty */ }
      if (x.status >= 200 && x.status < 300) resolve(data);
      else reject(new ApiError(data.error || `Upload failed (${x.status})`, x.status, data));
    };
    x.onerror = () => reject(new ApiError('Network error', 0));
    x.onabort = () => reject(new ApiError('Cancelled', -1));
    x.send(blob);
  });
}

// Uploads one file to an upload slot in chunks. Resumes after errors using the server's offset.
export async function uploadToSlot(
  slot: UploadSlot, file: File, chunkSize: number, onProgress: (n: number) => void, isCancelled: () => boolean,
): Promise<FileItem | undefined> {
  let offset = 0, failures = 0;
  for (;;) {
    if (isCancelled()) throw new ApiError('Cancelled', -1);
    const blob = file.slice(offset, Math.min(offset + chunkSize, file.size));
    try {
      const res = await putChunk(`/api/uploads/${slot.id}?offset=${offset}`, slot.token, blob, (n) => onProgress(offset + n));
      failures = 0;
      offset = res.received;
      onProgress(offset);
      if (res.done) return res.file;
    } catch (err) {
      const e = err as ApiError;
      if (e.status === 409 && e.data.received != null) { offset = e.data.received; continue; }
      if (e.status === -1 || (e.status >= 400 && e.status < 500 && e.status !== 408 && e.status !== 429)) throw e;
      if (++failures > 6) throw e;
      await sleep(Math.min(15000, 800 * 2 ** failures));
    }
  }
}

// run async tasks with a concurrency limit
export async function pool<T>(items: T[], limit: number, fn: (item: T, idx: number) => Promise<void>) {
  let i = 0;
  const workers = Array.from({ length: Math.min(limit, items.length) }, async () => {
    while (i < items.length) { const idx = i++; await fn(items[idx], idx); }
  });
  await Promise.all(workers);
}

// Files from a drop event, including folders (with relative paths).
export async function filesFromDrop(dt: DataTransfer): Promise<PickedFile[]> {
  const out: PickedFile[] = [];
  const entries = [...dt.items].map((it) => it.webkitGetAsEntry?.()).filter((e): e is FileSystemEntry => !!e);
  if (!entries.length || (entries.length === dt.files.length && entries.every((entry) => entry.isFile))) return [...dt.files].map((f) => ({ file: f, path: '' }));
  const readAll = (reader: FileSystemDirectoryReader) => new Promise<FileSystemEntry[]>((res, rej) => {
    const all: FileSystemEntry[] = [];
    const next = () => reader.readEntries((batch) => { if (!batch.length) res(all); else { all.push(...batch); next(); } }, rej);
    next();
  });
  async function walk(entry: FileSystemEntry, prefix: string) {
    if (entry.isFile) {
      const file = await new Promise<File>((res, rej) => (entry as FileSystemFileEntry).file(res, rej));
      out.push({ file, path: prefix ? `${prefix}/${file.name}` : '' });
    } else if (entry.isDirectory) {
      const kids = await readAll((entry as FileSystemDirectoryEntry).createReader());
      for (const k of kids) await walk(k, prefix ? `${prefix}/${entry.name}` : entry.name);
    }
  }
  for (const e of entries) await walk(e, '');
  return out;
}

export function pickFiles({ directory = false, multiple = true, accept = '' } = {}): Promise<File[]> {
  return new Promise((resolve) => {
    const inp = document.createElement('input');
    inp.type = 'file';
    inp.multiple = multiple;
    if (accept) inp.accept = accept;
    inp.style.display = 'none';
    if (directory) inp.webkitdirectory = true;
    inp.addEventListener('change', () => { resolve([...(inp.files || [])]); inp.remove(); });
    inp.addEventListener('cancel', () => { resolve([]); inp.remove(); });
    document.body.append(inp);
    inp.click();
  });
}

export function saveBlob(blob: Blob, name: string) {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = name;
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}
