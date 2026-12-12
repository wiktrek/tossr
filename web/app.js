// tossr frontend, no build step.

import { qrSvg, qrPng } from './qr.js';

// ---------------------------------------------------------------- utilities

const ICONS = {
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  file: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/>',
  image: '<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-5-5L5 21"/>',
  video: '<rect x="2" y="5" width="15" height="14" rx="2"/><path d="m17 10 5-3v10l-5-3"/>',
  audio: '<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>',
  archive: '<rect x="3" y="4" width="18" height="5" rx="1"/><path d="M5 9v10a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V9M10 13h4"/>',
  doc: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M9 13h6M9 17h6"/>',
  code: '<path d="m16 18 6-6-6-6M8 6l-6 6 6 6"/>',
  upload: '<path d="M12 16V4M7 9l5-5 5 5"/><path d="M4 16v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3"/>',
  download: '<path d="M12 4v12M7 11l5 5 5-5"/><path d="M4 16v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3"/>',
  share: '<path d="M10 14a4 4 0 0 0 5.66 0l3-3a4 4 0 0 0-5.66-5.66l-1 1"/><path d="M14 10a4 4 0 0 0-5.66 0l-3 3a4 4 0 0 0 5.66 5.66l1-1"/>',
  trash: '<path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3"/>',
  edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/>',
  move: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M10 13h6M13 10l3 3-3 3"/>',
  folderUp: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M12 17v-6M9 14l3-3 3 3"/>',
  shield: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/>',
  key: '<circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6M15.5 7.5l3 3L22 7l-3-3"/>',
  ban: '<circle cx="12" cy="12" r="9"/><path d="m5.7 5.7 12.6 12.6"/>',
  monitor: '<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>',
  refresh: '<path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  folderPlus: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M12 10v6M9 13h6"/>',
  inbox: '<path d="M22 12h-6l-2 3h-4l-2-3H2"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/>',
  users: '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.68 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.68a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/>',
  lock: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  x: '<path d="M18 6 6 18M6 6l12 12"/>',
  copy: '<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>',
  more: '<circle cx="12" cy="5" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="12" cy="19" r="1"/>',
  external: '<path d="M15 3h6v6M10 14 21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  pause: '<rect x="6" y="5" width="4" height="14" rx="1"/><rect x="14" y="5" width="4" height="14" rx="1"/>',
  play: '<path d="m6 4 14 8-14 8z"/>',
  chevron: '<path d="m6 9 6 6 6-6"/>',
  eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',
  user: '<path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>',
  mail: '<rect x="2" y="4" width="20" height="16" rx="2"/><path d="m22 6-10 7L2 6"/>',
  qr: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><path d="M14 14h3v3h-3zM20 14v.01M14 20h.01M17 20h4v-3"/>',
  list: '<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/>',
  grid: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>',
  hdd: '<path d="M22 12H2M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11zM6 16h.01M10 16h.01"/>',
};

function icon(name, cls = '') {
  const t = document.createElement('template');
  t.innerHTML = `<svg class="i ${cls}" viewBox="0 0 24 24" aria-hidden="true">${ICONS[name] || ICONS.file}</svg>`;
  return t.content.firstChild;
}

// h('div.cls#id', {attrs}, ...children)
function h(sel, attrs, ...children) {
  if (attrs == null || typeof attrs !== 'object' || attrs instanceof Node || Array.isArray(attrs)) {
    if (attrs != null) children.unshift(attrs);
    attrs = {};
  }
  const [, tag = 'div', rest = ''] = sel.match(/^([a-z0-9-]*)(.*)$/i);
  const el = document.createElement(tag || 'div');
  for (const m of rest.matchAll(/([.#])([^.#]+)/g)) {
    if (m[1] === '.') el.classList.add(m[2]); else el.id = m[2];
  }
  for (const [k, v] of Object.entries(attrs)) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2).toLowerCase(), v);
    else if (k === 'class') el.className += ' ' + v;
    else if (k === 'style' && typeof v === 'object') Object.assign(el.style, v);
    else if (k === 'value') el.value = v;
    else if (k === 'checked') el.checked = !!v;
    else if (k === 'html') el.innerHTML = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  append(el, children);
  return el;
}

function append(el, children) {
  for (const c of children.flat(Infinity)) {
    if (c == null || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}

// like el.replaceChildren but skips null/false and flattens arrays
function replace(el, ...children) {
  el.replaceChildren();
  return append(el, children);
}

const $ = (s, el = document) => el.querySelector(s);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function fmtSize(n) {
  if (n == null) return '';
  if (n < 1024) return `${n} B`;
  const u = ['KB', 'MB', 'GB', 'TB'];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
  return `${n >= 100 ? Math.round(n) : n.toFixed(1).replace(/\.0$/, '')} ${u[i]}`;
}

function fmtDate(ts, withTime = true) {
  if (!ts) return '';
  const d = new Date(ts * 1000);
  const opts = { year: 'numeric', month: 'short', day: 'numeric' };
  if (withTime) Object.assign(opts, { hour: '2-digit', minute: '2-digit' });
  return d.toLocaleString(undefined, opts);
}

function timeAgo(ts) {
  const s = Math.floor(Date.now() / 1000 - ts);
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  if (s < 86400 * 7) return `${Math.floor(s / 86400)} d ago`;
  return fmtDate(ts, false);
}

function timeLeft(ts) {
  const s = ts - Math.floor(Date.now() / 1000);
  if (s <= 0) return 'expired';
  if (s < 3600) return `${Math.ceil(s / 60)} min left`;
  if (s < 86400) return `${Math.ceil(s / 3600)} h left`;
  return `${Math.ceil(s / 86400)} days left`;
}

function fileKind(name, mime = '') {
  const ext = (name.split('.').pop() || '').toLowerCase();
  if (mime.startsWith('image/') || ['jpg', 'jpeg', 'png', 'gif', 'webp', 'avif', 'heic', 'svg', 'bmp'].includes(ext)) return 'image';
  if (mime.startsWith('video/') || ['mp4', 'mov', 'mkv', 'webm', 'avi'].includes(ext)) return 'video';
  if (mime.startsWith('audio/') || ['mp3', 'wav', 'flac', 'ogg', 'm4a', 'opus'].includes(ext)) return 'audio';
  if (['zip', 'rar', '7z', 'tar', 'gz', 'xz', 'bz2', 'zst'].includes(ext)) return 'archive';
  if (['pdf', 'doc', 'docx', 'odt', 'txt', 'md', 'rtf', 'xls', 'xlsx', 'ods', 'csv', 'ppt', 'pptx', 'odp', 'epub'].includes(ext)) return 'doc';
  if (['js', 'ts', 'go', 'py', 'rs', 'c', 'h', 'cpp', 'java', 'json', 'yml', 'yaml', 'toml', 'html', 'css', 'sh', 'sql', 'xml'].includes(ext)) return 'code';
  return 'file';
}

function fileIcon(name, mime) {
  const k = fileKind(name, mime);
  return h(`span.ficon.${k}`, icon(k));
}

function previewKind(f) {
  const m = f.mime || '';
  if (m === 'image/svg+xml') return null;
  if (m.startsWith('image/')) return 'image';
  if (m.startsWith('video/')) return 'video';
  if (m.startsWith('audio/')) return 'audio';
  if (m === 'application/pdf') return 'pdf';
  if (m.startsWith('text/') || m === 'application/json' || fileKind(f.name) === 'code') return 'text';
  return null;
}

// ---------------------------------------------------------------- API

class ApiError extends Error {
  constructor(msg, status, data) { super(msg); this.status = status; this.data = data || {}; }
}

async function api(method, path, body, headers = {}) {
  const opts = { method, headers: { 'X-Tossr': '1', ...headers }, credentials: 'same-origin' };
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  let res;
  try {
    res = await fetch(path, opts);
  } catch {
    throw new ApiError('Can’t reach the server', 0);
  }
  let data = null;
  try { data = await res.json(); } catch { /* empty */ }
  if (!res.ok) {
    if (res.status === 401 && path.startsWith('/api/') && !path.startsWith('/api/p/') && path !== '/api/login' && state.user) {
      state.user = null;
      navigate('/login');
    }
    if (res.status === 403 && data && data.must_change_password && state.user) {
      state.user.must_change_password = true;
      navigate('/change-password', true);
    }
    throw new ApiError((data && data.error) || `Request failed (${res.status})`, res.status, data);
  }
  return data;
}

// ---------------------------------------------------------------- toasts, menus, dialogs

function toast(msg, kind = '') {
  const t = h(`div.toast${kind ? '.' + kind : ''}`, { role: kind === 'error' ? 'alert' : 'status' }, msg);
  $('#toasts').append(t);
  setTimeout(() => t.remove(), kind === 'error' ? 5000 : 2600);
}

function fail(e) { toast(e.message || String(e), 'error'); }

async function copyText(text, what = 'Link') {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const ta = h('textarea', { style: { position: 'fixed', opacity: 0 } }, text);
    document.body.append(ta); ta.select(); document.execCommand('copy'); ta.remove();
  }
  toast(`${what} copied`);
}

let openMenuEl = null;
function closeMenu() {
  if (openMenuEl) { openMenuEl.remove(); openMenuEl = null; }
  document.querySelectorAll('.btn.open').forEach((b) => b.classList.remove('open'));
}
document.addEventListener('click', closeMenu);
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') closeMenu(); });
window.addEventListener('resize', closeMenu);
window.addEventListener('scroll', closeMenu, true);

function showMenu(anchor, items) {
  closeMenu();
  const m = h('div.menu', { role: 'menu' });
  // drop hidden items, then separators that would lead, trail or double up
  items = items.filter(Boolean).filter((it, i, a) => it !== '-' || (i > 0 && i < a.length - 1 && a[i + 1] !== '-'));
  for (const it of items) {
    if (it === '-') { m.append(h('hr')); continue; }
    m.append(h(`button${it.danger ? '.danger' : ''}`, {
      onclick: (e) => { e.stopPropagation(); closeMenu(); it.action(); },
    }, icon(it.icon), it.label));
  }
  document.body.append(m);
  const r = anchor.getBoundingClientRect();
  const mw = m.offsetWidth, mh = m.offsetHeight;
  let left = r.right - mw, top = r.bottom + 4;
  if (left < 8) left = 8;
  if (top + mh > innerHeight - 8) top = Math.max(8, r.top - mh - 4);
  m.style.left = left + 'px'; m.style.top = top + 'px';
  anchor.classList.add('open');
  openMenuEl = m;
}

function menuButton(items) {
  return h('button.btn.ghost.icon.sm', {
    title: 'More', 'aria-label': 'More actions',
    onclick: (e) => { e.stopPropagation(); const b = e.currentTarget; openMenuEl && b.classList.contains('open') ? closeMenu() : showMenu(b, items()); },
  }, icon('more'));
}

// modal({title, body, actions: [{label, primary, danger, onClick -> (return false to keep open)}], wide})
function modal({ title, body, actions = [], cls = '', onClose }) {
  const dlg = h(`dialog.modal${cls ? '.' + cls : ''}`);
  const close = () => { dlg.close(); };
  const foot = actions.length ? h('div.modal-foot', actions.map((a) => {
    const b = h(`button.btn${a.primary ? '.primary' : ''}${a.danger ? '.danger.solid' : ''}`, { type: a.submit ? 'submit' : 'button' }, a.label);
    b.addEventListener('click', async (e) => {
      if (a.submit) return; // handled by form submit
      e.preventDefault();
      await runAction(a, b);
    });
    return b;
  })) : null;
  async function runAction(a, b) {
    if (!a.onClick) return close();
    b.disabled = true;
    try {
      const r = await a.onClick();
      if (r !== false) close();
    } catch (err) { fail(err); } finally { b.disabled = false; }
  }
  const form = h('form', { method: 'dialog' },
    h('div.modal-head', h('h2', title), h('button.btn.ghost.icon.sm', { type: 'button', onclick: close, 'aria-label': 'Close' }, icon('x'))),
    h('div.modal-body', body),
    foot);
  form.addEventListener('submit', (e) => {
    e.preventDefault();
    const a = actions.find((x) => x.submit);
    if (a) runAction(a, foot.querySelector('button[type=submit]'));
  });
  dlg.append(form);
  dlg.addEventListener('close', () => { dlg.remove(); onClose && onClose(); });
  dlg.addEventListener('click', (e) => { if (e.target === dlg) close(); });
  document.body.append(dlg);
  dlg.showModal();
  const first = dlg.querySelector('input:not([type=checkbox]):not([readonly]), textarea');
  if (first) { first.focus(); if (first.select && first.dataset.select !== 'no') first.select(); }
  return { dlg, close };
}

function confirmDialog(title, text, { danger = true, label = 'Delete' } = {}) {
  return new Promise((resolve) => {
    let ok = false;
    modal({
      title, body: h('p.muted', text),
      actions: [{ label: 'Cancel' }, { label, danger, primary: !danger, onClick: () => { ok = true; } }],
      onClose: () => resolve(ok),
    });
  });
}

function inputDialog(title, label, value = '', { action = 'Save', placeholder = '' } = {}) {
  return new Promise((resolve) => {
    let result = null;
    const inp = h('input.input', { value, placeholder, required: true });
    modal({
      title, body: h('label.field', h('span', label), inp),
      actions: [{ label: 'Cancel' }, { label: action, primary: true, submit: true, onClick: () => { result = inp.value.trim(); if (!result) return false; } }],
      onClose: () => resolve(result),
    });
    // pre-select name without extension
    const dot = value.lastIndexOf('.');
    if (dot > 0) inp.setSelectionRange(0, dot);
  });
}

function field(label, input) {
  return h('label.field', h('span', label), input);
}

function checkbox(label, checked, name) {
  return h('label.check', h('input', { type: 'checkbox', checked, name }), h('span', label));
}

// size input: number + unit; returns element with .getBytes()
function sizeInput(bytes, placeholder = 'No limit') {
  let unit = 'MB', val = '';
  if (bytes > 0) {
    if (bytes % (1 << 30) === 0) { unit = 'GB'; val = bytes / (1 << 30); } else { unit = 'MB'; val = Math.round((bytes / (1 << 20)) * 100) / 100; }
  }
  const num = h('input.input', { type: 'number', min: '0', step: 'any', value: val, placeholder });
  const sel = h('select.input', ['MB', 'GB'].map((u) => h('option', { value: u, selected: u === unit }, u)));
  const el = h('div.inline-group', num, sel);
  el.getBytes = () => {
    const n = parseFloat(num.value);
    if (!n || n <= 0) return 0;
    return Math.round(n * (sel.value === 'GB' ? 1 << 30 : 1 << 20));
  };
  return el;
}

function linkBox(url, name) {
  return h('div.linkbox',
    h('input.input', { value: url, readonly: true, onclick: (e) => e.target.select(), 'data-select': 'no' }),
    h('button.btn', { type: 'button', onclick: () => copyText(url) }, icon('copy'), 'Copy'),
    h('button.btn.icon', { type: 'button', title: 'QR code', 'aria-label': 'QR code', onclick: () => qrDialog(url, name) }, icon('qr')));
}

const baseURL = () => state.baseURL || location.origin;

function saveBlob(blob, name) {
  const a = h('a', { href: URL.createObjectURL(blob), download: name });
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

// QR code for a link, with copy and download; name is used for the file name
function qrDialog(url, name) {
  const file = (name || 'link').replace(/[^\w.-]+/g, '-').replace(/^-|-$/g, '').toLowerCase() || 'link';
  modal({
    title: 'QR code',
    body: [
      h('div.qr', { html: qrSvg(url) }),
      h('p.small.muted.mono', { style: { textAlign: 'center', wordBreak: 'break-all' } }, url),
    ],
    actions: [
      { label: 'SVG', onClick: () => { saveBlob(new Blob([qrSvg(url)], { type: 'image/svg+xml' }), `${file}-qr.svg`); return false; } },
      { label: 'Download PNG', primary: true, onClick: async () => { saveBlob(await qrPng(url), `${file}-qr.png`); return false; } },
    ],
  });
}

// ---------------------------------------------------------------- chunked uploader

function putChunk(url, token, blob, onProgress) {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest();
    x.open('PUT', url);
    x.setRequestHeader('X-Tossr', '1');
    x.setRequestHeader('X-Upload-Token', token);
    x.setRequestHeader('Content-Type', 'application/octet-stream');
    x.upload.onprogress = (e) => onProgress(e.loaded);
    x.onload = () => {
      let data = {};
      try { data = JSON.parse(x.responseText); } catch { /* empty */ }
      if (x.status >= 200 && x.status < 300) resolve(data);
      else reject(new ApiError(data.error || `Upload failed (${x.status})`, x.status, data));
    };
    x.onerror = () => reject(new ApiError('Network error', 0));
    x.onabort = () => reject(new ApiError('Cancelled', -1));
    x.send(blob);
  });
}

// Uploads one File to an upload slot. Resumes after errors using the server's offset.
async function uploadToSlot(slot, file, chunkSize, onProgress, isCancelled) {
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
    } catch (e) {
      if (e.status === 409 && e.data.received != null) { offset = e.data.received; continue; }
      if (e.status === -1 || (e.status >= 400 && e.status < 500 && e.status !== 408 && e.status !== 429)) throw e;
      if (++failures > 6) throw e;
      await sleep(Math.min(15000, 800 * 2 ** failures));
    }
  }
}

// run async tasks with a concurrency limit
async function pool(items, limit, fn) {
  let i = 0;
  const workers = Array.from({ length: Math.min(limit, items.length) }, async () => {
    while (i < items.length) { const idx = i++; await fn(items[idx], idx); }
  });
  await Promise.all(workers);
}

// Collect files from a drop event, including folders (with relative paths).
async function filesFromDrop(dt) {
  const out = [];
  const entries = [...dt.items].map((it) => it.webkitGetAsEntry && it.webkitGetAsEntry()).filter(Boolean);
  if (!entries.length) return [...dt.files].map((f) => ({ file: f, path: '' }));
  const readAll = (reader) => new Promise((res, rej) => {
    const all = [];
    const next = () => reader.readEntries((batch) => { if (!batch.length) res(all); else { all.push(...batch); next(); } }, rej);
    next();
  });
  async function walk(entry, prefix) {
    if (entry.isFile) {
      const file = await new Promise((res, rej) => entry.file(res, rej));
      out.push({ file, path: prefix ? `${prefix}/${file.name}` : '' });
    } else if (entry.isDirectory) {
      const kids = await readAll(entry.createReader());
      for (const k of kids) await walk(k, prefix ? `${prefix}/${entry.name}` : entry.name);
    }
  }
  for (const e of entries) await walk(e, '');
  return out;
}

// ---------- owner upload manager (floating panel)

const uploads = {
  items: [], panel: null, collapsed: false,
  onFileDone: null,

  async add(entries, folderId) {
    if (!entries.length) return;
    const items = entries.map(({ file, path }) => ({ file, path, name: path || file.name, loaded: 0, status: 'queued', cancelled: false }));
    this.items.push(...items);
    this.render();
    // init in batches so huge folder drops don't hit request limits
    for (let i = 0; i < items.length; i += 500) {
      const batch = items.slice(i, i + 500);
      try {
        const res = await api('POST', '/api/uploads', {
          folder_id: folderId || '',
          files: batch.map((it) => ({ name: it.file.name, size: it.file.size, path: it.path })),
        });
        batch.forEach((it, j) => { it.slot = res.uploads[j]; it.chunk = res.chunk_size; });
      } catch (e) {
        batch.forEach((it) => { it.status = 'error'; it.error = e.message; });
        fail(e);
      }
    }
    this.render();
    await pool(items.filter((it) => it.slot), state.parallelUploads, (it) => this.run(it));
  },

  async run(it) {
    if (it.cancelled) return;
    it.status = 'uploading';
    this.render();
    try {
      await uploadToSlot(it.slot, it.file, it.chunk, (n) => { it.loaded = n; this.renderItem(it); }, () => it.cancelled);
      it.status = 'done';
      it.loaded = it.file.size;
      this.onFileDone && this.onFileDone();
    } catch (e) {
      if (it.cancelled) return;
      it.status = 'error'; it.error = e.message;
    }
    this.render();
  },

  cancel(it) {
    it.cancelled = true;
    if (it.slot && it.status !== 'done') {
      api('DELETE', `/api/uploads/${it.slot.id}`, undefined, { 'X-Upload-Token': it.slot.token }).catch(() => {});
    }
    it.status = 'cancelled';
    this.render();
  },

  render() {
    if (!this.items.length) { this.panel && this.panel.remove(); this.panel = null; return; }
    const active = this.items.filter((i) => i.status === 'uploading' || i.status === 'queued').length;
    const done = this.items.filter((i) => i.status === 'done').length;
    const head = h('div.upanel-head',
      h('span.grow', active ? `Uploading ${active} file${active > 1 ? 's' : ''}…` : `${done} upload${done !== 1 ? 's' : ''} complete`),
      h('button.btn.ghost.icon.sm', { onclick: () => { this.collapsed = !this.collapsed; this.render(); }, title: 'Collapse' }, icon('chevron')),
      active ? null : h('button.btn.ghost.icon.sm', { onclick: () => { this.items = []; this.render(); }, title: 'Close' }, icon('x')));
    const list = h('div.upanel-list', this.items.map((it) => {
      it.el = h('div.uitem');
      this.renderItem(it);
      return it.el;
    }));
    const p = h(`div.upanel${this.collapsed ? '.collapsed' : ''}`, head, list);
    if (this.panel) this.panel.replaceWith(p); else document.body.append(p);
    this.panel = p;
  },

  renderItem(it) {
    if (!it.el) return;
    const pct = it.file.size ? Math.round((it.loaded / it.file.size) * 100) : (it.status === 'done' ? 100 : 0);
    const st = { queued: 'Waiting', uploading: `${pct}%`, done: 'Done', error: it.error || 'Failed', cancelled: 'Cancelled' }[it.status];
    it.el.className = `uitem ${it.status}`;
    replace(it.el, 
      h('div.top', h('span.grow.ellipsis', { title: it.name }, it.name), h('span.st', st),
        (it.status === 'uploading' || it.status === 'queued') ? h('button.btn.ghost.icon.sm', { onclick: () => this.cancel(it), title: 'Cancel' }, icon('x')) : null),
      h('div.bar', h('div', { style: { width: `${it.status === 'done' ? 100 : pct}%` } })));
  },
};

window.addEventListener('beforeunload', (e) => {
  if (uploads.items.some((i) => i.status === 'uploading' || i.status === 'queued') || state.publicUploading) {
    e.preventDefault(); e.returnValue = '';
  }
});

// ---------------------------------------------------------------- router & state

const state = { user: null, setupNeeded: false, signup: false, baseURL: '', chunkSize: 8 << 20, parallelUploads: 3, version: '' };
const app = $('#app');

async function loadStatus() {
  const s = await api('GET', '/api/status');
  state.user = s.user; state.setupNeeded = s.setup_needed; state.signup = s.signup;
  state.baseURL = s.base_url; state.chunkSize = s.chunk_size; state.parallelUploads = s.parallel_uploads || 3; state.version = s.version;
  state.activityDays = s.activity_days;
}

async function refreshUsage() {
  try { await loadStatus(); renderUsage(); } catch { /* ignore */ }
}

function navigate(path, replace = false) {
  if (replace) history.replaceState({}, '', path); else history.pushState({}, '', path);
  route();
}

window.addEventListener('popstate', () => route());
document.addEventListener('click', (e) => {
  const a = e.target.closest('a[data-link]');
  if (!a || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
  e.preventDefault();
  navigate(a.getAttribute('href'));
});

const routes = [
  [/^\/d\/([^/]+)\/?$/, (m) => publicDropPage(decodeURIComponent(m[1])), 'public'],
  [/^\/s\/([^/]+)\/?$/, (m) => publicSharePage(decodeURIComponent(m[1])), 'public'],
  [/^\/login$/, () => authPage('login'), 'auth'],
  [/^\/signup$/, () => authPage('signup'), 'auth'],
  [/^\/setup$/, () => authPage('setup'), 'auth'],
  [/^\/change-password$/, () => forcedPasswordPage(), 'pending'],
  [/^\/$/, () => filesPage(''), 'app'],
  [/^\/folder\/([^/]+)$/, (m) => filesPage(m[1]), 'app'],
  [/^\/drops$/, () => dropsPage(), 'app'],
  [/^\/drops\/([^/]+)$/, (m) => dropDetailPage(m[1]), 'app'],
  [/^\/shares$/, () => sharesPage(), 'app'],
  [/^\/activity$/, () => activityPage(), 'app'],
  [/^\/settings$/, () => settingsPage(), 'app'],
  [/^\/admin(?:\/(settings|activity|roles|security))?$/, (m) => adminPage(m[1] || 'users'), 'app'],
];

let routeSeq = 0;
async function route() {
  closeMenu();
  currentFolder = null;
  const seq = ++routeSeq;
  const path = location.pathname;
  const match = routes.find(([re]) => re.test(path));
  if (!match) return navigate('/', true);
  const [re, fn, kind] = match;
  if (kind === 'public') { document.title = 'tossr'; return fn(path.match(re)); }
  if (state.setupNeeded && path !== '/setup') return navigate('/setup', true);
  if (kind === 'auth') {
    if (state.user) return navigate('/', true);
    return fn(path.match(re));
  }
  if (!state.user) return navigate('/login', true);
  if (state.user.must_change_password && kind !== 'pending') return navigate('/change-password', true);
  if (kind === 'pending') return state.user.must_change_password ? fn() : navigate('/', true);
  ensureShell();
  setActiveNav(path);
  state.routeSeq = seq;
  try { await fn(path.match(re)); } catch (e) { if (seq === routeSeq) { fail(e); } }
}

const isCurrent = (seq) => seq === routeSeq;

// permission check for the logged-in user (admins can do everything)
const can = (p) => !!state.user && (state.user.is_admin || !!(state.user.perms && state.user.perms[p]));
const displayName = (u) => (u.display_name || u.username);

// ---------------------------------------------------------------- shell

let shell = null;
function ensureShell() {
  if (shell && app.contains(shell.root)) return shell;
  const u = state.user;
  const navItem = (href, ic, label) => h('a', { href, 'data-link': true, 'data-nav': href }, icon(ic), h('span', label));
  const usage = h('div.usage');
  const main = h('main.main');
  const root = h('div.shell',
    h('aside.sidebar',
      h('a.brand', { href: '/', 'data-link': true }, h('img', { src: '/favicon.svg', alt: '' }), h('span', 'tossr')),
      h('nav.nav',
        navItem('/', 'folder', 'Files'),
        navItem('/drops', 'inbox', 'Drops'),
        navItem('/shares', 'share', 'Shared links'),
        navItem('/activity', 'clock', 'Activity'),
        u.is_admin ? navItem('/admin', 'shield', 'Administration') : null,
        navItem('/settings', 'settings', 'Settings')),
      h('div.spacer'),
      usage,
      h('div.userbox',
        h('div.grow.who', h('div.ellipsis', displayName(u)), h('div.small.faint', u.is_admin ? 'Admin' : 'Member')),
        themeButton(),
        h('button.btn.ghost.icon.sm', { title: 'Log out', onclick: logout }, icon('logout')))),
    main);
  replace(app, root);
  shell = { root, main, usage };
  renderUsage();
  return shell;
}

// ---------- theme

const THEMES = [['system', 'monitor', 'System'], ['light', 'sun', 'Light'], ['dark', 'moon', 'Dark']];
const themeMode = () => (window.tossrTheme ? window.tossrTheme.get() : 'system');

function themeButton() {
  const btn = h('button.btn.ghost.icon.sm');
  const sync = () => {
    const [, ic, label] = THEMES.find(([m]) => m === themeMode()) || THEMES[0];
    replace(btn, icon(ic));
    btn.title = `Theme: ${label}`;
  };
  btn.addEventListener('click', () => {
    const i = THEMES.findIndex(([m]) => m === themeMode());
    window.tossrTheme.set(THEMES[(i + 1) % THEMES.length][0]);
    sync();
  });
  sync();
  return btn;
}

function themePicker() {
  const seg = h('div.segmented', THEMES.map(([m, ic, label]) => h('label',
    h('input', { type: 'radio', name: 'theme', value: m, checked: m === themeMode() }),
    h('span', icon(ic), label))));
  seg.addEventListener('change', (e) => { window.tossrTheme.set(e.target.value); shell = null; route(); });
  return seg;
}

function renderUsage() {
  if (!shell || !state.user) return;
  const { used, quota } = state.user;
  const pct = quota ? Math.min(100, (used / quota) * 100) : 0;
  replace(shell.usage, 
    h('div.k', 'Storage'),
    quota ? h(`div.meter${pct > 95 ? '.danger' : pct > 80 ? '.warn' : ''}`, h('div', { style: { width: pct + '%' } })) : null,
    h('div', quota ? `${fmtSize(used)} of ${fmtSize(quota)}` : `${fmtSize(used)} used`));
}

function setActiveNav(path) {
  shell.root.querySelectorAll('[data-nav]').forEach((a) => {
    const n = a.dataset.nav;
    a.classList.toggle('active', n === '/' ? (path === '/' || path.startsWith('/folder/')) : path.startsWith(n));
  });
}

function setMain(...children) {
  replace(shell.main, ...children.flat());
}

async function logout() {
  await api('POST', '/api/logout').catch(() => {});
  state.user = null; shell = null;
  navigate('/login');
}

// ---------------------------------------------------------------- auth pages

function authPage(mode) {
  document.title = 'tossr';
  const titles = { login: 'Log in', signup: 'Create an account', setup: 'First run: create the admin account.' };
  const user = h('input.input', { name: 'username', autocomplete: 'username', required: true });
  const dname = h('input.input', { name: 'display_name', autocomplete: 'name', placeholder: 'Optional' });
  const email = h('input.input', { type: 'email', name: 'email', autocomplete: 'email', placeholder: 'Optional' });
  const pass = h('input.input', { type: 'password', name: 'password', autocomplete: mode === 'login' ? 'current-password' : 'new-password', required: true });
  const code = h('input.input', { name: 'code', autocomplete: 'one-time-code', inputmode: 'numeric', placeholder: '123456', maxlength: 12 });
  const err = h('div.error-box.hidden');
  const btn = h('button.btn.primary.block', { type: 'submit' }, mode === 'login' ? 'Log in' : 'Create account');
  const credFields = h('div.stack',
    field(mode === 'login' ? 'Username or email' : 'Username', user),
    mode !== 'login' ? field('Display name', dname) : null,
    mode !== 'login' ? field('Email', email) : null,
    field('Password', pass));
  // second step, shown when the account has two-factor sign-in
  const codeStep = h('div.stack.hidden',
    h('label.field', h('span', 'Code from your authenticator app'), code, h('span.hint', 'Lost your phone? Enter one of your recovery codes instead.')),
    h('a.small', { href: '#', onclick: (e) => { e.preventDefault(); codeStep.classList.add('hidden'); credFields.classList.remove('hidden'); code.value = ''; pass.focus(); } }, '← Use a different account'));
  const form = h('form.stack', credFields, codeStep, err, btn);
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    btn.disabled = true; err.classList.add('hidden');
    try {
      await api('POST', `/api/${mode}`, { username: user.value, password: pass.value, code: code.value, display_name: dname.value, email: email.value });
      await loadStatus();
      shell = null;
      navigate('/', true);
    } catch (ex) {
      if (ex.data && ex.data.totp_required && codeStep.classList.contains('hidden')) {
        credFields.classList.add('hidden'); codeStep.classList.remove('hidden'); code.focus();
      } else {
        err.textContent = ex.message; err.classList.remove('hidden');
        if (ex.data && ex.data.totp_required) code.select();
      }
    } finally { btn.disabled = false; }
  });
  const local = /^(localhost|127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|\[?::1\]?$)/.test(location.hostname) || location.hostname.endsWith('.local');
  const insecure = location.protocol === 'http:' && !local
    ? h('p.notice.small', 'This connection isn\'t encrypted (no HTTPS). Your password and files can be read by others on the network.')
    : null;
  replace(app, h('div.auth', h('div.card',
    h('div.brand', h('img', { src: '/favicon.svg', alt: '' }), 'tossr'),
    h('p.lead', titles[mode]),
    insecure,
    form,
    mode === 'login' && state.signup ? h('p.small.muted', { style: { marginTop: '16px' } }, 'No account? ', h('a', { href: '/signup', 'data-link': true }, 'Sign up')) : null,
    mode === 'signup' ? h('p.small.muted', { style: { marginTop: '16px' } }, 'Have an account? ', h('a', { href: '/login', 'data-link': true }, 'Log in')) : null)));
  user.focus();
}

// ---------------------------------------------------------------- files page

let dragDepth = 0;
let currentFolder = null; // id of folder being shown in files page ('' = root), null if not on files page
const overlay = h('div.drop-overlay', h('div', icon('upload'), 'Drop to upload'));
document.body.append(overlay);

document.addEventListener('dragenter', (e) => {
  if (currentFolder === null || !can('upload') || !e.dataTransfer.types.includes('Files')) return;
  dragDepth++; overlay.classList.add('on');
});
document.addEventListener('dragleave', () => { if (--dragDepth <= 0) { dragDepth = 0; overlay.classList.remove('on'); } });
document.addEventListener('dragover', (e) => { if (currentFolder !== null && e.dataTransfer.types.includes('Files')) e.preventDefault(); });
document.addEventListener('drop', async (e) => {
  dragDepth = 0; overlay.classList.remove('on');
  if (currentFolder === null) return;
  e.preventDefault();
  if (!can('upload')) return;
  const files = await filesFromDrop(e.dataTransfer);
  uploads.add(files, currentFolder);
});

function pickFiles({ directory = false, multiple = true, accept = '' } = {}) {
  return new Promise((resolve) => {
    const inp = h('input', { type: 'file', multiple, accept: accept || null, style: { display: 'none' } });
    if (directory) inp.webkitdirectory = true;
    inp.addEventListener('change', () => { resolve([...inp.files]); inp.remove(); });
    document.body.append(inp);
    inp.click();
  });
}

async function filesPage(folderId) {
  const seq = routeSeq;
  currentFolder = null;
  const data = await api('GET', `/api/folders/${folderId || 'root'}`);
  if (!isCurrent(seq)) return;
  currentFolder = folderId;
  const title = data.path.length ? data.path[data.path.length - 1].name : 'Files';
  document.title = `${title} · tossr`;

  const reload = () => { if (location.pathname === (folderId ? `/folder/${folderId}` : '/')) route(); };
  let reloadTimer = null;
  uploads.onFileDone = () => { clearTimeout(reloadTimer); reloadTimer = setTimeout(() => { reload(); refreshUsage(); }, 400); };

  const crumbs = h('div.crumbs',
    data.path.length ? h('a', { href: '/', 'data-link': true }, 'Files') : h('span.cur', 'Files'),
    data.path.map((f, i) => [h('span.sep', '/'), i === data.path.length - 1 ? h('span.cur', f.name) : h('a', { href: `/folder/${f.id}`, 'data-link': true }, f.name)]));

  const searchInp = h('input.input', { type: 'search', placeholder: 'Search files', 'aria-label': 'Search' });
  let searchTimer;
  searchInp.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(async () => {
      const q = searchInp.value.trim();
      if (!q) { shown = [data.folders, data.files, false]; return replace(listWrap, renderListing(...shown, reload)); }
      const r = await api('GET', `/api/search?q=${encodeURIComponent(q)}`).catch(fail);
      if (r) { shown = [r.folders, r.files, true]; replace(listWrap, renderListing(...shown, reload)); }
    }, 220);
  });

  const uploadBtn = h('button.btn.primary', { onclick: async () => { const f = await pickFiles(); uploads.add(f.map((file) => ({ file, path: '' })), folderId); } }, icon('upload'), 'Upload');
  const head = h('div.page-head',
    h('div.grow', crumbs),
    h('div.search', icon('search'), searchInp),
    can('organize') ? h('button.btn', { onclick: () => newFolder(folderId, reload) }, icon('folderPlus'), h('span.hide-sm', 'New folder')) : null,
    !can('upload') ? null : h('button.btn.icon', {
      title: 'Upload a folder',
      onclick: async () => {
        const f = await pickFiles({ directory: true });
        uploads.add(f.map((file) => ({ file, path: file.webkitRelativePath || '' })), folderId);
      },
    }, icon('folderUp')),
    can('upload') ? uploadBtn : null);

  let shown = [data.folders, data.files, false];
  const listWrap = h('div', renderListing(...shown, reload));
  const viewToggle = h('div.segmented.view-toggle', [['list', 'list', 'List'], ['grid', 'grid', 'Grid']].map(([v, ic, label]) => h('label', { title: label },
    h('input', { type: 'radio', name: 'view', value: v, checked: viewMode.get() === v }), h('span', icon(ic), h('span.sr', label)))));
  viewToggle.addEventListener('change', (e) => { viewMode.set(e.target.value); replace(listWrap, renderListing(shown[0], shown[1], reload, shown[2])); });
  head.insertBefore(viewToggle, head.children[2]);
  setMain(head, listWrap);
}

// list or grid, remembered per browser
const viewMode = {
  get() { try { return localStorage.getItem('tossr-view') === 'grid' ? 'grid' : 'list'; } catch { return 'list'; } },
  set(v) { try { localStorage.setItem('tossr-view', v); } catch { /* private mode */ } },
};

// small square preview: the thumbnail when there is one, else the type icon
function fileThumb(f, url) {
  if (!f.thumb) return fileIcon(f.name, f.mime);
  const img = h('img.thumb', { src: url || `/api/files/${f.id}/thumb`, alt: '', loading: 'lazy', decoding: 'async' });
  img.addEventListener('error', () => img.replaceWith(fileIcon(f.name, f.mime)));
  return img;
}

function folderMenu(f, reload) {
  return [
    can('share') ? { icon: 'share', label: 'Share link', action: () => shareDialog({ folder: f }) } : null,
    { icon: 'download', label: 'Download as zip', action: () => { location.href = `/api/folders/${f.id}/zip`; } },
    '-',
    can('organize') ? { icon: 'edit', label: 'Rename', action: () => renameItem('folders', f, reload) } : null,
    can('organize') ? { icon: 'move', label: 'Move', action: () => moveItem('folders', f, reload) } : null,
    '-',
    can('delete') ? { icon: 'trash', label: 'Delete', danger: true, action: () => deleteItem('folders', f, reload) } : null,
  ];
}

function fileMenu(f, reload, isSearch) {
  return [
    { icon: 'eye', label: 'Open', action: () => previewDialog(f, `/api/files/${f.id}/download`) },
    { icon: 'download', label: 'Download', action: () => { location.href = `/api/files/${f.id}/download`; } },
    can('share') ? { icon: 'share', label: 'Share link', action: () => shareDialog({ file: f }) } : null,
    '-',
    isSearch && f.folder_id ? { icon: 'folder', label: 'Show in folder', action: () => navigate(`/folder/${f.folder_id}`) } : null,
    can('organize') ? { icon: 'edit', label: 'Rename', action: () => renameItem('files', f, reload) } : null,
    can('organize') ? { icon: 'move', label: 'Move', action: () => moveItem('files', f, reload) } : null,
    '-',
    can('delete') ? { icon: 'trash', label: 'Delete', danger: true, action: () => deleteItem('files', f, reload) } : null,
  ];
}

function renderListing(folders, files, reload, isSearch = false) {
  if (!folders.length && !files.length) {
    return h('div.card', h('div.empty',
      h('h2', isSearch ? 'No matches' : 'Empty folder'),
      h('p', isSearch ? 'Search looks at file and folder names.' : can('upload') ? 'Drop files or folders onto this page to upload them.' : null)));
  }
  const open = (f) => previewDialog(f, `/api/files/${f.id}/download`);
  const stop = (e) => e.stopPropagation();

  if (viewMode.get() === 'grid') {
    const tile = (cls, onclick, preview, name, meta, items) => h(`div.tile${cls}`, { onclick, tabindex: 0, onkeydown: (e) => { if (e.key === 'Enter') onclick(); } },
      h('div.tile-preview', preview),
      h('div.tile-foot',
        h('div.grow', h('div.ellipsis', { title: name }, name), h('div.small.faint', meta)),
        h('div', { onclick: stop }, menuButton(items))));
    return h('div.grid',
      folders.map((f) => tile('.folder', () => navigate(`/folder/${f.id}`), h('span.ficon.folder', icon('folder')), f.name, fmtDate(f.created_at, false), () => folderMenu(f, reload))),
      files.map((f) => tile(f.thumb ? '.has-thumb' : '', () => open(f), fileThumb(f), f.name, fmtSize(f.size), () => fileMenu(f, reload, isSearch))));
  }

  const rows = [];
  for (const f of folders) {
    rows.push(h('tr.clickable', { onclick: () => navigate(`/folder/${f.id}`) },
      h('td', h('div.fname', h('span.ficon.folder', icon('folder')), h('span.label', f.name))),
      h('td.num.hide-sm', '—'),
      h('td.num.hide-sm', fmtDate(f.created_at, false)),
      h('td.actions', h('div.row', { style: { justifyContent: 'flex-end', gap: '2px' } },
        can('share') ? h('button.btn.ghost.icon.sm', { title: 'Share', onclick: (e) => { stop(e); shareDialog({ folder: f }); } }, icon('share')) : null,
        menuButton(() => folderMenu(f, reload))))));
  }
  for (const f of files) {
    rows.push(h('tr.clickable', { onclick: () => open(f) },
      h('td', h('div.fname', fileThumb(f), h('span.label', { title: f.name }, f.name),
        f.drop_id ? h('span.badge.tag', { title: 'Received through a drop' }, 'drop') : null)),
      h('td.num.hide-sm', fmtSize(f.size)),
      h('td.num.hide-sm', fmtDate(f.created_at, false)),
      h('td.actions', h('div.row', { style: { justifyContent: 'flex-end', gap: '2px' } },
        h('a.btn.ghost.icon.sm', { title: 'Download', href: `/api/files/${f.id}/download`, onclick: stop }, icon('download')),
        can('share') ? h('button.btn.ghost.icon.sm', { title: 'Share', onclick: (e) => { stop(e); shareDialog({ file: f }); } }, icon('share')) : null,
        menuButton(() => fileMenu(f, reload, isSearch))))));
  }
  return h('div.card', h('table.table',
    h('thead', h('tr', h('th', 'Name'), h('th.num.hide-sm', 'Size'), h('th.num.hide-sm', 'Added'), h('th'))),
    h('tbody', rows)));
}

async function newFolder(parentId, reload) {
  const name = await inputDialog('New folder', 'Name', '', { action: 'Create' });
  if (!name) return;
  try { await api('POST', '/api/folders', { parent_id: parentId || '', name }); reload(); } catch (e) { fail(e); }
}

async function renameItem(kind, item, reload) {
  const name = await inputDialog('Rename', 'New name', item.name);
  if (!name || name === item.name) return;
  try { await api('PATCH', `/api/${kind}/${item.id}`, { name }); reload(); } catch (e) { fail(e); }
}

async function deleteItem(kind, item, reload) {
  const what = kind === 'folders' ? 'this folder and everything inside it' : 'this file';
  if (!(await confirmDialog(`Delete “${item.name}”?`, `This permanently deletes ${what}. Share links to it will stop working.`))) return;
  try { await api('DELETE', `/api/${kind}/${item.id}`); toast('Deleted'); reload(); refreshUsage(); } catch (e) { fail(e); }
}

// folder picker; resolves to folder id ('' = root) or null
async function pickFolder(title, { exclude = null, current = '', action = 'Move here' } = {}) {
  const tree = await api('GET', '/api/tree');
  const children = {};
  for (const f of tree) (children[f.parent_id] ||= []).push(f);
  let selected = current;
  const list = h('div', { style: { maxHeight: '50vh', overflow: 'auto', margin: '0 -6px' } });
  const rowFor = (id, name, depth) => h('button.btn.ghost.block', {
    type: 'button', 'data-id': id,
    style: { justifyContent: 'flex-start', paddingLeft: `${10 + depth * 18}px`, fontWeight: 500 },
    onclick: (e) => { selected = id; list.querySelectorAll('button').forEach((b) => b.classList.toggle('primary', b === e.currentTarget)); },
  }, icon(id ? 'folder' : 'hdd'), name);
  const walk = (pid, depth) => {
    for (const f of children[pid] || []) {
      if (f.id === exclude) continue;
      list.append(rowFor(f.id, f.name, depth));
      walk(f.id, depth + 1);
    }
  };
  list.append(rowFor('', 'Files (root)', 0));
  walk('', 1);
  list.querySelector(`[data-id="${CSS.escape(current)}"]`)?.classList.add('primary');
  return new Promise((resolve) => {
    let result = null;
    modal({ title, body: list, actions: [{ label: 'Cancel' }, { label: action, primary: true, onClick: () => { result = selected; } }], onClose: () => resolve(result) });
  });
}

async function moveItem(kind, item, reload) {
  const dest = await pickFolder(`Move “${item.name}”`, { exclude: kind === 'folders' ? item.id : null, current: kind === 'folders' ? item.parent_id : item.folder_id });
  if (dest === null) return;
  try { await api('PATCH', `/api/${kind}/${item.id}`, { folder_id: dest }); toast('Moved'); reload(); } catch (e) { fail(e); }
}

// ---------- preview

function previewDialog(f, url) {
  const kind = previewKind(f);
  const inline = url + (url.includes('?') ? '&' : '?') + 'inline=1';
  let content;
  if (kind === 'image') content = h('img', { src: inline, alt: f.name });
  else if (kind === 'video') content = h('video', { src: inline, controls: true, autoplay: true });
  else if (kind === 'audio') content = h('audio', { src: inline, controls: true, autoplay: true, style: { width: '90%', margin: '40px 0' } });
  else if (kind === 'pdf') content = h('iframe', { src: inline, title: f.name });
  else if (kind === 'text') {
    content = h('pre', 'Loading…');
    fetch(inline, { headers: { Range: 'bytes=0-262143' } }).then((r) => r.text()).then((t) => { content.textContent = t + (f.size > 262144 ? '\n\n… (truncated, download to see the whole file)' : ''); }).catch(() => { content.textContent = 'Could not load preview.'; });
  } else {
    content = h('div.empty', h('h2', 'No preview for this file type'), h('p', f.mime));
  }
  modal({
    title: f.name, cls: kind ? 'preview' : '',
    body: [h('div.preview-box', content), h('div.row.small.muted', h('span.grow', `${fmtSize(f.size)} · added ${fmtDate(f.created_at)}`))],
    actions: [{ label: 'Close' }, { label: 'Download', primary: true, onClick: () => { location.href = url; } }],
  });
}

// ---------- shares

const EXPIRY_OPTS = [['0', 'Never expires'], ['3600', '1 hour'], ['86400', '1 day'], ['604800', '7 days'], ['2592000', '30 days']];

function shareMeta(s) {
  const parts = [];
  if (s.allow_upload) parts.push(s.strip_metadata || s.random_names || s.hide_ip ? 'accepts uploads (private)' : 'accepts uploads');
  if (s.has_password) parts.push('password');
  if (s.expires_at) parts.push(timeLeft(s.expires_at));
  parts.push(s.max_downloads ? `${s.downloads}/${s.max_downloads} downloads` : `${s.downloads} downloads`);
  return parts.join(' · ');
}

async function shareDialog({ file, folder }) {
  const target = file || folder;
  const q = file ? `file_id=${file.id}` : `folder_id=${folder.id}`;
  let list = await api('GET', `/api/shares?${q}`).catch(() => []);
  const links = h('div.stack', { style: { gap: '10px' } });
  const renderLinks = () => replace(links, list.map((s) => h('div.stack', { style: { gap: '4px' } },
    h('div.linkbox',
      h('input.input', { value: `${baseURL()}/s/${s.token}`, readonly: true, onclick: (e) => e.target.select(), 'data-select': 'no' }),
      h('button.btn.icon', { type: 'button', title: 'Copy', onclick: () => copyText(`${baseURL()}/s/${s.token}`) }, icon('copy')),
      h('button.btn.icon', { type: 'button', title: 'QR code', onclick: () => qrDialog(`${baseURL()}/s/${s.token}`, target.name) }, icon('qr')),
      h('button.btn.icon.danger', {
        type: 'button', title: 'Remove link',
        onclick: async () => {
          try { await api('DELETE', `/api/shares/${s.id}`); list = list.filter((x) => x !== s); renderLinks(); } catch (e) { fail(e); }
        },
      }, icon('trash'))),
    h('div.small.faint', shareMeta(s)))));
  renderLinks();

  const maxSecs = state.user.is_admin ? 0 : (state.user.max_share_days || 0) * 86400;
  const expOpts = maxSecs ? [...EXPIRY_OPTS.filter(([v]) => +v > 0 && +v < maxSecs), [String(maxSecs), `${plural(state.user.max_share_days, 'day')} (longest allowed)`]] : EXPIRY_OPTS;
  const exp = h('select.input', expOpts.map(([v, l]) => h('option', { value: v }, l)));
  const resetExp = () => { exp.value = maxSecs ? String(maxSecs) : '0'; };
  resetExp();
  const maxd = h('input.input', { type: 'number', min: '0', placeholder: 'Unlimited downloads' });
  const pw = h('input.input', { type: 'text', placeholder: 'No password', autocomplete: 'off' });
  const upl = folder && can('share_upload') ? checkbox('People with the link can also upload files here', false) : null;
  const uplOn = () => !!(upl && upl.querySelector('input').checked);
  const privacy = privacyChecks();
  const uplOpts = h('div.stack.hidden', { style: { gap: '10px', paddingLeft: '24px' } }, privacy.el);
  const warn = h('p.notice.small.hidden');
  const checkWarn = () => {
    uplOpts.classList.toggle('hidden', !uplOn());
    const msgs = [];
    if (folder && !pw.value && !+exp.value) msgs.push('Anyone with this link can see everything in this folder, including files you add later.');
    if (uplOn() && !pw.value && !+exp.value) msgs.push('They can also add files to it, using your storage, until you remove the link. Set an expiry or password.');
    warn.textContent = msgs.join(' ');
    warn.classList.toggle('hidden', !msgs.length);
  };
  const opts = h('details.more', h('summary', 'Options'), h('div.stack', { style: { marginTop: '10px' } }, h('div.grid2', exp, maxd), pw, upl, uplOpts, warn));
  opts.addEventListener('input', checkWarn);
  opts.addEventListener('change', checkWarn);
  opts.addEventListener('toggle', checkWarn);
  const create = h('button.btn.primary.block', {
    type: 'button',
    onclick: async () => {
      create.disabled = true;
      try {
        const s = await api('POST', '/api/shares', {
          file_id: file ? file.id : '', folder_id: folder ? folder.id : '', password: pw.value,
          expires_at: +exp.value ? Math.floor(Date.now() / 1000) + +exp.value : 0, max_downloads: +maxd.value || 0,
          allow_upload: uplOn(), ...(uplOn() ? privacy.value() : {}),
        });
        await copyText(`${baseURL()}/s/${s.token}`, 'Link');
        list = [s, ...list]; renderLinks();
        pw.value = ''; maxd.value = ''; resetExp(); opts.open = false;
        if (upl) upl.querySelector('input').checked = false;
        privacy.reset(); checkWarn();
      } catch (err) { fail(err); } finally { create.disabled = false; }
    },
  }, icon('share'), 'Create link');
  modal({ title: `Share “${target.name}”`, body: [links, opts, create] });
}

async function sharesPage() {
  const seq = routeSeq;
  document.title = 'Shared links · tossr';
  const list = await api('GET', '/api/shares');
  if (!isCurrent(seq)) return;
  const head = h('div.page-head', h('h1', 'Shared links'));
  if (!list.length) {
    return setMain(head, h('div.card', h('div.empty', h('h2', 'No shared links'), h('p', 'Links you create from the Files page show up here.'))));
  }
  const rows = list.map((s) => h('tr',
    h('td', h('div.fname', s.file_id ? fileIcon(s.target_name) : h('span.ficon.folder', icon('folder')),
      h('div', { style: { minWidth: 0 } }, h('div.label', s.target_name), h('div.small.faint.ellipsis', shareMeta(s))))),
    h('td.actions', h('div.row', { style: { gap: '2px' } },
      h('button.btn.ghost.icon.sm', { title: 'Copy link', onclick: () => copyText(`${baseURL()}/s/${s.token}`) }, icon('copy')),
      h('button.btn.ghost.icon.sm', { title: 'QR code', onclick: () => qrDialog(`${baseURL()}/s/${s.token}`, s.target_name) }, icon('qr')),
      h('button.btn.ghost.icon.sm', {
        title: 'Remove link',
        onclick: async () => {
          if (!(await confirmDialog('Remove this link?', 'It will stop working immediately.', { label: 'Remove' }))) return;
          try { await api('DELETE', `/api/shares/${s.id}`); route(); } catch (e) { fail(e); }
        },
      }, icon('trash'))))));
  setMain(head, h('div.card', h('table.table', h('tbody', rows))));
}

// ---------------------------------------------------------------- privacy

const METADATA_NOTE = 'Photos (JPEG, PNG, WebP) lose their location, camera and author details. Other files, such as PDFs, documents, videos and iPhone HEIC photos, are kept as they are and can still contain names or locations.';

// three privacy checkboxes for uploads from other people
function privacyChecks(p = {}) {
  const strip = checkbox('Remove location and camera details from photos', !!p.strip_metadata);
  const names = checkbox('Replace file names with random ones', !!p.random_names);
  const ip = checkbox("Don't record senders' IP address or device", !!p.hide_ip);
  const on = (c) => c.querySelector('input').checked;
  return {
    el: h('div.stack', { style: { gap: '8px' } }, h('div.checks.col', strip, names, ip), h('p.small.faint', METADATA_NOTE)),
    value: () => ({ strip_metadata: on(strip), random_names: on(names), hide_ip: on(ip) }),
    reset: () => [strip, names, ip].forEach((c) => { c.querySelector('input').checked = false; }),
  };
}

// what a sender is told about how their upload is handled
function privacyNote(p) {
  if (!p) return null;
  const parts = [];
  if (p.strip_metadata) parts.push('location and camera details are removed from photos');
  if (p.random_names) parts.push('file names are replaced');
  if (p.hide_ip) parts.push('your IP address is not recorded');
  if (!parts.length) return null;
  const text = parts.join(', ');
  return h('p.small.muted.privacy-note', icon('shield'), `${text[0].toUpperCase()}${text.slice(1)}.`);
}

// text with `code` spans
function richText(t) {
  return t.split('`').map((part, i) => (i % 2 ? h('code', part) : part));
}

// ---------------------------------------------------------------- activity log

const plural = (n, one, many = one + 's') => `${n} ${n === 1 ? one : many}`;

// one line describing an event; the account it concerns is shown separately in the admin view
function eventText(e) {
  const d = e.detail || {};
  const t = e.target;
  switch (e.kind) {
    case 'login': return d.agent ? `Signed in (${d.agent})` : 'Signed in';
    case 'login_failed': return d.reason === 'disabled' ? 'Sign-in refused: account disabled'
      : d.reason === 'totp' ? 'Failed sign-in: wrong two-factor code' : 'Failed sign-in: wrong password';
    case 'signup': return 'Created an account';
    case 'password_changed': return 'Changed password';
    case 'session_revoked': return 'Signed out a device';
    case 'user_created': return `Created user ${t}`;
    case 'user_updated': return `Changed ${t}${d.changed && d.changed.length ? ': ' + d.changed.join(', ').replaceAll('_', ' ') : ''}`;
    case 'user_deleted': return `Deleted user ${t} and ${plural(d.files || 0, 'file')}`;
    case 'password_reset': return `Reset the password of ${t}`;
    case 'sessions_revoked': return `Signed out ${e.owner || 'a user'} on ${plural(d.count || 0, 'device')}`;
    case 'settings_updated': return 'Changed server settings';
    case 'role_created': return `Created role ${t}`;
    case 'role_updated': return `Changed role ${t}`;
    case 'role_deleted': return `Deleted role ${t}`;
    case 'share_created': return `Created a share link for ${t}`;
    case 'share_deleted': return `Removed the share link for ${t}`;
    case 'share_download': return `${t} downloaded through the link to ${d.link || t}${d.agent ? ` (${d.agent})` : ''}`;
    case 'share_upload': return `${plural(d.files || 0, 'file')} (${fmtSize(d.size || 0)}) uploaded through the link to ${t}`;
    case 'drop_created': return `Created drop ${t}`;
    case 'drop_deleted': return `Deleted drop ${t}`;
    case 'drop_upload': return `${d.from || 'Someone'} sent ${plural(d.files || 0, 'file')} (${fmtSize(d.size || 0)}) to ${t}`;
    case 'webhook_failed': return `Webhook for ${t} failed: ${d.error || 'no response'}`;
    case 'file_deleted': return `Deleted ${t}${d.via ? ` over ${d.via}` : ''}`;
    case 'folder_deleted': return `Deleted folder ${t} with ${plural(d.files || 0, 'file')}${d.via ? ` over ${d.via}` : ''}`;
    case 'totp_enabled': return 'Turned on two-factor sign-in';
    case 'totp_disabled': return 'Turned off two-factor sign-in';
    case 'totp_reset': return `Turned off two-factor sign-in for ${t}`;
    case 'recovery_code_used': return `Signed in with a recovery code (${plural(d.left ?? 0, 'code')} left)`;
    case 'webdav_login_failed': return `Failed WebDAV sign-in${d.agent ? ` (${d.agent})` : ''}`;
    case 'app_password_created': return `Created WebDAV password “${t}”`;
    case 'app_password_deleted': return `Removed WebDAV password “${t}”`;
    default: return `${e.kind.replaceAll('_', ' ')}${t ? ': ' + t : ''}`;
  }
}

const ACTIVITY_FILTERS = [['', 'Everything'], ['login', 'Sign-ins'], ['share', 'Share links'], ['drop', 'Drops'], ['user', 'User changes']];

// activity table with a kind filter and "load more"; admin adds who/account columns
function activityView(endpoint, { admin = false } = {}) {
  const tbody = h('tbody');
  const more = h('button.btn', { type: 'button' }, 'Load older');
  const filter = h('select.input', { style: { width: 'auto' } },
    ACTIVITY_FILTERS.filter(([k]) => admin || k !== 'user').map(([v, l]) => h('option', { value: v }, l)));
  let last = 0;
  const who = (e) => e.actor || (e.actor_id ? 'deleted user' : 'visitor');
  async function load(reset) {
    if (reset) { last = 0; tbody.replaceChildren(); }
    const q = new URLSearchParams({ limit: '50' });
    if (last) q.set('before', last);
    if (filter.value) q.set('kind', filter.value);
    let list;
    try { list = await api('GET', `${endpoint}${endpoint.includes('?') ? '&' : '?'}${q}`); } catch (e) { return fail(e); }
    for (const e of list) {
      tbody.append(h(`tr${e.kind.endsWith('_failed') ? '.warn-row' : ''}`,
        h('td.num', { title: fmtDate(e.at) }, timeAgo(e.at)),
        admin ? h('td.hide-sm', who(e)) : null,
        h('td.what', eventText(e)),
        admin ? h('td.hide-sm.muted', e.owner && e.owner !== e.actor ? e.owner : '') : null,
        h('td.hide-sm.mono.faint', e.ip)));
    }
    if (list.length) last = list[list.length - 1].id;
    more.classList.toggle('hidden', list.length < 50);
    if (reset && !list.length) tbody.append(h('tr', h('td', { colspan: 5 }, h('div.empty', h('p', 'Nothing recorded yet.')))));
  }
  more.addEventListener('click', () => load(false));
  filter.addEventListener('change', () => load(true));
  load(true);
  return h('div.stack',
    h('div.row', filter, h('span.grow'), h('span.small.faint', `Kept for ${plural(state.activityDays || 90, 'day')}`)),
    h('div.card', h('table.table',
      h('thead', h('tr', h('th.num', 'When'), admin ? h('th.hide-sm', 'By') : null, h('th', 'What'), admin ? h('th.hide-sm', 'Account') : null, h('th.hide-sm', 'Address'))),
      tbody)),
    h('div', more));
}

function activityPage() {
  document.title = 'Activity · tossr';
  setMain(h('div.page-head', h('h1', 'Activity')), activityView('/api/activity'));
}

// ---------------------------------------------------------------- drops (owner)

function dropUrl(d) { return `${baseURL()}/d/${d.slug}`; }

function dropStatus(d) {
  const now = Date.now() / 1000;
  if (!d.active) return h('span.badge', 'Paused');
  if (d.expires_at && d.expires_at < now) return h('span.badge.danger', 'Expired');
  if (d.max_submissions && d.submission_count >= d.max_submissions) return h('span.badge.warn', 'Limit reached');
  if (d.max_total_size && d.bytes_received >= d.max_total_size) return h('span.badge.warn', 'Full');
  return h('span.badge.ok', 'Open');
}

// short human summary of a drop's limits
function dropSummary(d) {
  const p = [`${d.submission_count}${d.max_submissions ? '/' + d.max_submissions : ''} uploads`,
    `${fmtSize(d.bytes_received)}${d.max_total_size ? ' of ' + fmtSize(d.max_total_size) : ''}`];
  if (d.max_file_size) p.push(`≤ ${fmtSize(d.max_file_size)}/file`);
  if (d.allowed_types) p.push(d.allowed_types.split(',').join(' '));
  if (d.has_password) p.push('password');
  if (d.expires_at) p.push(timeLeft(d.expires_at));
  if (d.webhook_url) p.push('webhook');
  return p.join(' · ');
}

async function dropsPage() {
  const seq = routeSeq;
  document.title = 'Drops · tossr';
  const list = await api('GET', '/api/drops');
  if (!isCurrent(seq)) return;
  const newBtn = can('drops') ? h('button.btn.primary', { onclick: () => dropEditor(null) }, icon('plus'), 'New drop') : null;
  const head = h('div.page-head', h('h1.grow', 'Drops'), list.length ? newBtn : null);
  if (!list.length) {
    return setMain(head, h('div.card', h('div.empty',
      h('h2', 'No drops yet'),
      h('p', 'A drop is a public upload link. People can send you files through it without an account, within limits you set.'),
      newBtn)));
  }
  const rows = list.map((d) => h('tr.clickable', { onclick: () => navigate(`/drops/${d.id}`) },
    h('td', h('div.fname', h('span.ficon.folder', icon('inbox')),
      h('div', { style: { minWidth: 0 } },
        h('div.row', { style: { gap: '8px' } }, h('span.label', d.title), dropStatus(d)),
        h('div.small.faint.ellipsis', dropSummary(d))))),
    h('td.actions', h('button.btn.sm', { onclick: (e) => { e.stopPropagation(); copyText(dropUrl(d)); } }, icon('copy'), h('span.hide-sm', 'Copy link')))));
  setMain(head, h('div.card', h('table.table', h('tbody', rows))));
}

const WEBHOOK_FORMATS = [['auto', 'Detect'], ['ntfy', 'ntfy'], ['discord', 'Discord'], ['slack', 'Slack'], ['gotify', 'Gotify'], ['json', 'JSON']];

function dropEditor(d) {
  const isNew = !d;
  d = d || { title: '', description: '', slug: '', active: true, allow_message: true, subfolders: true, require_name: false, require_email: false };
  const title = h('input.input', { value: d.title, placeholder: 'e.g. Wedding photos', required: true, maxlength: 120 });
  const desc = h('textarea.input', { placeholder: 'Message for uploaders (optional)', rows: 2 }, d.description);
  const slug = h('input.input', { value: d.slug, placeholder: 'random', pattern: '[a-z0-9][a-z0-9\\-]{1,62}[a-z0-9]' });
  let folderId = d.folder_id || '';
  const folderLabel = h('span.grow.ellipsis', d.folder_id ? (d.folder_path || []).join(' / ') || 'Chosen folder' : 'Drops / <title>');
  const folderBtn = h('button.btn.block', {
    type: 'button',
    onclick: async () => {
      const id = await pickFolder('Save uploads to…', { current: folderId, action: 'Choose' }).catch(fail);
      if (id == null) return;
      folderId = id;
      const tree = await api('GET', '/api/tree');
      const by = Object.fromEntries(tree.map((f) => [f.id, f]));
      const parts = []; let cur = id;
      while (cur && by[cur]) { parts.unshift(by[cur].name); cur = by[cur].parent_id; }
      folderLabel.textContent = id ? parts.join(' / ') : 'Files';
    },
  }, icon('folder'), folderLabel);

  const maxFile = sizeInput(d.max_file_size);
  const maxTotal = sizeInput(d.max_total_size);
  const maxFiles = h('input.input', { type: 'number', min: '0', value: d.max_files || '', placeholder: 'No limit' });
  const maxSubs = h('input.input', { type: 'number', min: '0', value: d.max_submissions || '', placeholder: 'No limit' });
  const types = h('input.input', { value: d.allowed_types || '', placeholder: 'Any, e.g. .pdf, image/*' });
  const toLocal = (ts) => { const t = new Date(ts * 1000); t.setMinutes(t.getMinutes() - t.getTimezoneOffset()); return t.toISOString().slice(0, 16); };
  const expires = h('input.input', { type: 'datetime-local', value: d.expires_at ? toLocal(d.expires_at) : '' });
  const pw = h('input.input', { type: 'text', autocomplete: 'off', placeholder: d.has_password ? '•••••• (unchanged)' : 'None' });
  const clearPw = d.has_password ? checkbox('Remove password', false) : null;
  const reqName = checkbox('Ask for name', d.require_name);
  const reqEmail = checkbox('Ask for email', d.require_email);
  const allowMsg = checkbox('Allow a message', d.allow_message);
  const subf = checkbox('Folder per upload', d.subfolders);
  const val = (c) => c.querySelector('input').checked;
  const privacy = privacyChecks(d);
  const privacyBox = h('details.more', { open: !!(d.strip_metadata || d.random_names || d.hide_ip) },
    h('summary', 'Privacy'), h('div', { style: { marginTop: '12px' } }, privacy.el));
  // a drop with no password, size limit or closing date is open to anyone forever
  const openWarn = h('p.notice.small');
  const checkOpen = () => {
    const open = !pw.value && !(d.has_password && !(clearPw && val(clearPw))) && !maxTotal.getBytes() && !expires.value;
    openWarn.textContent = 'Anyone who finds this link can upload as much as they like, for as long as the drop is open. Consider setting a total size, a closing date or a password.';
    openWarn.classList.toggle('hidden', !open);
  };

  // notifications
  const hookUrl = h('input.input', { type: 'url', value: d.webhook_url || '', placeholder: 'https://ntfy.sh/my-topic' });
  const hookFmt = h('select.input', { style: { width: 'auto' } }, WEBHOOK_FORMATS.map(([v, l]) => h('option', { value: v, selected: v === (d.webhook_format || 'auto') }, l)));
  const hookTest = h('button.btn', {
    type: 'button',
    onclick: async () => {
      hookTest.disabled = true;
      try {
        const r = await api('POST', `/api/drops/${isNew ? 'new' : d.id}/webhook-test`, { url: hookUrl.value, format: hookFmt.value, title: title.value });
        toast(`Test sent (${WEBHOOK_FORMATS.find(([v]) => v === r.format)[1]})`);
      } catch (e) { fail(e); } finally { hookTest.disabled = false; }
    },
  }, 'Send test');
  const hooks = can('webhooks') || d.webhook_url ? h('details.more', { open: !!d.webhook_url },
    h('summary', 'Notifications'),
    h('div.stack', { style: { marginTop: '12px' } },
      h('label.field', h('span', 'Webhook URL'), h('div.inline-group', hookUrl, hookFmt, hookTest),
        h('span.hint', 'Called when someone finishes sending files. ntfy, Discord, Slack and Gotify URLs are recognised; anything else receives JSON.')))) : null;

  const more = h('details.more', { open: !isNew },
    h('summary', 'Limits & options'),
    h('div.stack', { style: { marginTop: '12px', gap: '14px' } },
      h('div.grid2',
        field('Link', h('div.inline-group', h('span.prefix', '/d/'), slug)),
        field('Save to', folderBtn),
        field('Max file size', maxFile),
        field('Max files per upload', maxFiles),
        field('Total size', maxTotal),
        field('Max uploads', maxSubs),
        field('Allowed types', types),
        field('Closes on', expires),
        field('Password', pw), clearPw ? h('div', { style: { alignSelf: 'end', paddingBottom: '8px' } }, clearPw) : h('div')),
      h('div.checks', reqName, reqEmail, allowMsg, subf)));
  more.addEventListener('input', checkOpen);
  more.addEventListener('change', checkOpen);
  checkOpen();

  modal({
    title: isNew ? 'New drop' : 'Edit drop', cls: 'wide',
    body: [field('Title', title), field('Description', desc), more, openWarn, privacyBox, hooks],
    actions: [{ label: 'Cancel' }, {
      label: isNew ? 'Create' : 'Save', primary: true, submit: true,
      onClick: async () => {
        const payload = {
          title: title.value, description: desc.value, slug: slug.value.trim().toLowerCase(), folder_id: folderId,
          max_file_size: maxFile.getBytes(), max_total_size: maxTotal.getBytes(),
          max_files: +maxFiles.value || 0, max_submissions: +maxSubs.value || 0, allowed_types: types.value,
          expires_at: expires.value ? Math.floor(new Date(expires.value).getTime() / 1000) : 0,
          require_name: val(reqName), require_email: val(reqEmail), allow_message: val(allowMsg), subfolders: val(subf), active: d.active,
          webhook_url: hookUrl.value.trim(), webhook_format: hookFmt.value, ...privacy.value(),
        };
        if (pw.value) payload.password = pw.value;
        else if (clearPw && val(clearPw)) payload.password = '';
        const saved = isNew ? await api('POST', '/api/drops', payload) : await api('PUT', `/api/drops/${d.id}`, payload);
        if (isNew) { await copyText(dropUrl(saved), 'Drop link'); navigate(`/drops/${saved.id}`); } else route();
      },
    }],
  });
}

async function dropDetailPage(id) {
  const seq = routeSeq;
  const { drop: d, submissions } = await api('GET', `/api/drops/${id}`);
  if (!isCurrent(seq)) return;
  document.title = `${d.title} · tossr`;
  const editable = can('drops');
  const toggle = async () => {
    try {
      await api('PUT', `/api/drops/${d.id}`, { ...d, active: !d.active, password: undefined });
      toast(d.active ? 'Paused' : 'Reopened'); route();
    } catch (e) { fail(e); }
  };
  const head = h('div.page-head',
    h('div.grow', { style: { minWidth: 0 } },
      h('a.back', { href: '/drops', 'data-link': true }, '← Drops'),
      h('div.row', { style: { marginTop: '4px' } }, h('h1.ellipsis', d.title), dropStatus(d))),
    editable ? h('button.btn', { onclick: toggle }, icon(d.active ? 'pause' : 'play'), d.active ? 'Pause' : 'Resume') : null,
    editable ? h('button.btn', { onclick: () => dropEditor(d) }, icon('edit'), 'Edit') : null,
    menuButton(() => [
      { icon: 'external', label: 'Open upload page', action: () => window.open(dropUrl(d), '_blank') },
      d.folder_id ? { icon: 'folder', label: 'Open folder', action: () => navigate(`/folder/${d.folder_id}`) } : null,
      '-',
      {
        icon: 'trash', label: 'Delete drop', danger: true,
        action: async () => {
          if (!(await confirmDialog('Delete this drop?', 'The link stops working. Received files are kept.'))) return;
          try { await api('DELETE', `/api/drops/${d.id}`); toast('Drop deleted'); navigate('/drops'); } catch (e) { fail(e); }
        },
      },
    ]));

  const top = h('div.card.pad.stack', { style: { gap: '8px' } },
    linkBox(dropUrl(d), d.slug),
    h('div.small.muted', dropSummary(d), d.folder_path ? ` · saved to ${d.folder_path.join(' / ')}` : ''));

  const subs = submissions.length ? submissions.map((s) => h('div.card.sub',
    h('div.row',
      h('div.grow', { style: { minWidth: 0 } },
        h('div.ellipsis', { style: { fontWeight: 500 } }, s.name || s.email || 'Anonymous',
          s.name && s.email ? h('span.muted', { style: { fontWeight: 400 } }, ` · ${s.email}`) : null),
        h('div.small.faint', `${timeAgo(s.created_at)} · ${s.file_count} file${s.file_count !== 1 ? 's' : ''} · ${fmtSize(s.total_size)}`,
          s.status === 'pending' ? ' · incomplete' : '')),
      menuButton(() => [
        s.folder_id ? { icon: 'folder', label: 'Open folder', action: () => navigate(`/folder/${s.folder_id}`) } : null,
        s.email ? { icon: 'mail', label: 'Copy email', action: () => copyText(s.email, 'Email') } : null,
        '-',
        { icon: 'x', label: 'Remove from list', action: async () => { try { await api('DELETE', `/api/submissions/${s.id}`); route(); } catch (e) { fail(e); } } },
        can('delete') && {
          icon: 'trash', label: 'Delete with files', danger: true,
          action: async () => {
            if (!(await confirmDialog('Delete this upload and its files?', 'The files are permanently deleted.'))) return;
            try { await api('DELETE', `/api/submissions/${s.id}?files=1`); route(); refreshUsage(); } catch (e) { fail(e); }
          },
        },
      ])),
    s.message ? h('div.msg', s.message) : null,
    s.files.length ? h('div.flist', s.files.map((f) => h('a', {
      href: `/api/files/${f.id}/download`,
      onclick: (e) => { e.preventDefault(); previewDialog(f, `/api/files/${f.id}/download`); },
    }, fileThumb(f), h('span.grow.ellipsis', f.name), h('span.small.faint', fmtSize(f.size))))) : null))
    : [h('div.card', h('div.empty', h('h2', 'Nothing received yet'), h('p', 'Uploads sent through this link will appear here.')))];

  setMain(head, h('div.stack', { style: { gap: '14px' } }, top, subs));
}

// ---------------------------------------------------------------- settings & admin

function describeUA(ua = '') {
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : /curl|Go-http|python/i.test(ua) ? 'Script / API' : 'Browser';
  const os = /iPhone|iPad/.test(ua) ? 'iOS' : /Android/.test(ua) ? 'Android' : /Windows/.test(ua) ? 'Windows' : /Mac OS/.test(ua) ? 'macOS' : /Linux/.test(ua) ? 'Linux' : '';
  return os ? `${browser} on ${os}` : browser;
}

function sessionRow(s, onRevoke) {
  return h('div.row', { style: { padding: '10px 0', borderBottom: '1px solid var(--border)' } },
    h('span.ficon', icon('monitor')),
    h('div.grow', { style: { minWidth: 0 } },
      h('div', { style: { fontWeight: 550 } }, describeUA(s.user_agent), s.current ? h('span.badge.ok', { style: { marginLeft: '8px' } }, 'This device') : null),
      h('div.small.faint.ellipsis', `${s.ip || 'unknown IP'} · active ${timeAgo(s.last_seen_at || s.created_at)} · signed in ${fmtDate(s.created_at, false)}`)),
    onRevoke && !s.current ? h('button.btn.sm', { type: 'button', onclick: () => onRevoke(s) }, 'Sign out') : null);
}

// permission key, label in the role editor, short form for summaries, group
const PERM_INFO = [
  ['upload', 'Upload files', 'upload', 'Files'],
  ['organize', 'Create folders, rename and move', 'organize', 'Files'],
  ['delete', 'Delete files and folders', 'delete', 'Files'],
  ['share', 'Create share links', 'share', 'Sharing'],
  ['share_upload', 'Share links that accept uploads', 'upload links', 'Sharing'],
  ['drops', 'Create drops', 'drops', 'Drops'],
  ['webhooks', 'Drop webhooks', 'webhooks', 'Drops'],
  ['webdav', 'WebDAV access', 'WebDAV', 'Access'],
];

function permText(perms, isAdmin = false) {
  if (isAdmin) return 'Everything';
  const on = PERM_INFO.filter(([k]) => perms[k]).map(([, , short]) => short);
  if (!on.length) return 'Read only';
  if (on.length === PERM_INFO.length) return 'Everything except administration';
  const s = on.join(', ');
  return s[0].toUpperCase() + s.slice(1);
}

let adminRoles = { roles: [], default_role: '' };

function roleSelect(current, { admin = false, isAdmin = false, disabled = false } = {}) {
  const sel = h('select.input', { disabled },
    admin ? h('option', { value: '@admin', selected: isAdmin }, 'Administrator') : null,
    adminRoles.roles.map((r) => h('option', { value: r.id, selected: !isAdmin && r.id === current }, r.name)));
  return sel;
}

function rolesView() {
  const rows = adminRoles.roles.map((r) => h('tr.clickable', { onclick: () => roleEditor(r) },
    h('td', h('div.row', h('span.label', r.name), r.id === adminRoles.default_role ? h('span.badge.tag', 'default') : null)),
    h('td.hide-sm.small.muted', permText(r.perms), r.max_share_days ? `; links up to ${plural(r.max_share_days, 'day')}` : ''),
    h('td.num', plural(r.users, 'user')),
    h('td.actions', menuButton(() => [
      { icon: 'edit', label: 'Edit role', action: () => roleEditor(r) },
      { icon: 'plus', label: 'Duplicate', action: () => roleEditor({ ...r, id: null, name: `${r.name} copy` }) },
      '-',
      r.id === adminRoles.default_role ? null : { icon: 'trash', label: 'Delete role', danger: true, action: () => deleteRoleDialog(r) },
    ]))));
  return h('div.stack',
    h('p.muted', 'Roles decide what accounts can do. Administrators can do everything and manage the server.'),
    h('div.card', h('table.table',
      h('thead', h('tr', h('th', 'Role'), h('th.hide-sm', 'Allows'), h('th.num', 'Accounts'), h('th'))),
      h('tbody', rows))));
}

function roleEditor(r) {
  const isNew = !r || !r.id;
  r = r || { name: '', perms: { upload: true, organize: true, delete: true, share: true, share_upload: false, drops: true, webhooks: false, webdav: false }, max_share_days: 0 };
  const name = h('input.input', { value: r.name, required: true, maxlength: 40, placeholder: 'e.g. Family' });
  const boxes = PERM_INFO.map(([k, label]) => { const c = checkbox(label, r.perms[k], k); c.dataset.perm = k; return c; });
  const days = h('input.input', { type: 'number', min: '0', max: '3650', value: r.max_share_days || '', placeholder: 'No limit' });
  const groups = [...new Set(PERM_INFO.map((p) => p[3]))].map((g) => h('div.stack', { style: { gap: '6px' } },
    h('div.section-title', g),
    boxes.filter((b) => PERM_INFO.find((p) => p[0] === b.dataset.perm)[3] === g),
    g === 'Sharing' ? h('label.field', { style: { maxWidth: '220px', marginTop: '4px' } }, h('span', 'Longest link lifetime (days)'), days) : null));
  modal({
    title: isNew ? 'New role' : `Edit ${r.name}`,
    body: [field('Name', name), h('div.grid2', { style: { gap: '18px 24px' } }, groups)],
    actions: [{ label: 'Cancel' }, {
      label: isNew ? 'Create role' : 'Save', primary: true, submit: true,
      onClick: async () => {
        const payload = {
          name: name.value.trim(), max_share_days: +days.value || 0,
          perms: Object.fromEntries(boxes.map((c) => [c.dataset.perm, c.querySelector('input').checked])),
        };
        if (isNew) await api('POST', '/api/admin/roles', payload); else await api('PUT', `/api/admin/roles/${r.id}`, payload);
        toast(isNew ? 'Role created' : 'Role saved');
        route();
      },
    }],
  });
}

function deleteRoleDialog(r) {
  const others = adminRoles.roles.filter((x) => x.id !== r.id);
  const sel = h('select.input', others.map((x) => h('option', { value: x.id, selected: x.id === adminRoles.default_role }, x.name)));
  modal({
    title: `Delete ${r.name}?`,
    body: r.users ? [h('p.muted', `${plural(r.users, 'account')} ${r.users === 1 ? 'has' : 'have'} this role.`), field('Move them to', sel)] : h('p.muted', 'No accounts use this role.'),
    actions: [{ label: 'Cancel' }, {
      label: 'Delete role', danger: true,
      onClick: async () => { await api('DELETE', `/api/admin/roles/${r.id}?move_to=${encodeURIComponent(sel.value)}`); toast('Role deleted'); route(); },
    }],
  });
}

// settings-page section: label column on the left, content on the right
function section(title, desc, ...content) {
  return h('section.section', h('header', h('h2', title), desc ? h('p', desc) : null), h('div.stack', content));
}

async function settingsPage() {
  const seq = routeSeq;
  document.title = 'Settings · tossr';
  const [sessions, appPasswords] = await Promise.all([
    api('GET', '/api/me/sessions').catch(() => []),
    can('webdav') ? api('GET', '/api/me/app-passwords').catch(() => []) : null,
  ]);
  if (!isCurrent(seq)) return;
  const u = state.user;

  // profile
  const dname = h('input.input', { value: u.display_name, placeholder: u.username, autocomplete: 'name' });
  const email = h('input.input', { type: 'email', value: u.email, placeholder: 'you@example.com', autocomplete: 'email' });
  const profile = h('form.stack',
    h('div.grid2', field('Display name', dname), field('Email', email)),
    h('div', h('button.btn.primary', { type: 'submit' }, 'Save profile')));
  profile.addEventListener('submit', async (e) => {
    e.preventDefault();
    try {
      await api('PATCH', '/api/me', { display_name: dname.value, email: email.value });
      await loadStatus(); shell = null; toast('Profile saved'); route();
    } catch (ex) { fail(ex); }
  });

  // password
  const cur = h('input.input', { type: 'password', autocomplete: 'current-password' });
  const nw = h('input.input', { type: 'password', autocomplete: 'new-password' });
  const pwForm = h('form.stack', h('div.grid2', field('Current password', cur), field('New password', nw)),
    h('div', h('button.btn.primary', { type: 'submit' }, 'Change password')));
  pwForm.addEventListener('submit', async (e) => {
    e.preventDefault();
    try { await api('POST', '/api/me/password', { current: cur.value, new: nw.value }); toast('Password changed. Other devices were signed out.'); route(); } catch (ex) { fail(ex); }
  });

  const sessList = h('div', { style: { marginTop: '-10px' } }, sessions.map((s) => sessionRow(s, async (x) => {
    try { await api('DELETE', `/api/me/sessions/${x.id}`); toast('Signed out'); route(); } catch (ex) { fail(ex); }
  })));

  setMain(
    h('div.page-head', h('h1', 'Settings')),
    h('div',
      section('Account', null, h('dl.kv',
        h('dt', 'Username'), h('dd', u.username),
        h('dt', 'Role'), h('dd', u.is_admin ? 'Administrator' : u.role || 'None'),
        h('dt', 'Can'), h('dd', permText(u.perms, u.is_admin)),
        h('dt', 'Storage'), h('dd', u.quota ? `${fmtSize(u.used)} of ${fmtSize(u.quota)}` : `${fmtSize(u.used)}, no quota`))),
      section('Profile', 'Shown to people who use your drops.', profile),
      section('Password', 'Changing it signs out your other devices.', pwForm),
      section('Two-factor sign-in', 'Asks for a code from an authenticator app after your password.', twoFactorView(u)),
      section('Privacy', null, privacySetting(u)),
      appPasswords ? section('WebDAV', 'Open your files as a network drive in Finder, Windows Explorer, a phone file manager or rclone. Sign in with your username and an app password.', webdavView(appPasswords)) : null,
      section('Appearance', null, themePicker()),
      section('Devices', 'Where you are signed in.', sessList),
      h('p.version', `tossr ${state.version}`)));
}

function privacySetting(u) {
  const box = checkbox('Remove location and camera details from photos I upload', !!u.strip_metadata);
  box.querySelector('input').addEventListener('change', async (e) => {
    try {
      await api('PATCH', '/api/me', { strip_metadata: e.target.checked });
      state.user.strip_metadata = e.target.checked;
      toast(e.target.checked ? 'Photos you upload will be cleaned' : 'Photos you upload are kept as they are');
    } catch (ex) { e.target.checked = !e.target.checked; fail(ex); }
  });
  return h('div.stack', { style: { gap: '8px' } }, box,
    h('p.small.faint', 'Applies to uploads in the browser from now on. Files you already have, and files added over WebDAV, are not changed. ' + METADATA_NOTE));
}

function webdavView(list) {
  const url = `${baseURL().replace(/\/$/, '')}/dav/`;
  const rows = list.map((p) => h('div.row', { style: { padding: '10px 0', borderBottom: '1px solid var(--border)' } },
    h('span.ficon', icon('key')),
    h('div.grow', { style: { minWidth: 0 } },
      h('div', { style: { fontWeight: 550 } }, p.name),
      h('div.small.faint.ellipsis', `created ${fmtDate(p.created_at, false)} · ${p.last_used_at ? `used ${timeAgo(p.last_used_at)}${p.last_ip ? ' from ' + p.last_ip : ''}` : 'never used'}`)),
    h('button.btn.sm', {
      type: 'button',
      onclick: async () => {
        if (!await confirmDialog(`Remove “${p.name}”?`, 'Anything signed in with it stops working.', { label: 'Remove' })) return;
        try { await api('DELETE', `/api/me/app-passwords/${p.id}`); toast('App password removed'); route(); } catch (e) { fail(e); }
      },
    }, 'Remove')));
  return h('div.stack',
    h('dl.kv', h('dt', 'Address'), h('dd', linkBox(url, 'WebDAV')), h('dt', 'Username'), h('dd', state.user.username)),
    rows.length ? h('div', rows) : null,
    h('div', h('button.btn', { type: 'button', onclick: newAppPasswordDialog }, icon('plus'), 'New app password')));
}

function newAppPasswordDialog() {
  const name = h('input.input', { placeholder: 'e.g. Laptop, Phone, Backup job', maxlength: 80, required: true });
  modal({
    title: 'New app password',
    body: [h('p.muted', 'Create one per device, so you can remove it if the device is lost.'), field('Name', name)],
    actions: [{ label: 'Cancel' }, {
      label: 'Create', primary: true, submit: true,
      onClick: async () => {
        try {
          const r = await api('POST', '/api/me/app-passwords', { name: name.value });
          setTimeout(() => appPasswordDialog(r.app_password.name, r.password));
          route();
        } catch (e) { fail(e); return false; }
      },
    }],
  });
}

function appPasswordDialog(name, pw) {
  modal({
    title: `App password for ${name}`,
    body: [
      h('p.muted', 'Enter it in the app together with your username. It is shown only now.'),
      h('pre.codes', pw),
    ],
    actions: [{ label: 'Copy', onClick: () => { copyText(pw, 'Password'); return false; } }, { label: 'Done', primary: true }],
  });
}

function passwordPrompt(title, text, action) {
  return new Promise((resolve) => {
    let result = null;
    const inp = h('input.input', { type: 'password', autocomplete: 'current-password', required: true });
    modal({
      title, body: [text ? h('p.muted', text) : null, field('Your password', inp)],
      actions: [{ label: 'Cancel' }, { label: action, primary: true, submit: true, onClick: () => { result = inp.value; if (!result) return false; } }],
      onClose: () => resolve(result),
    });
  });
}

function recoveryCodesDialog(codes) {
  const text = codes.join('\n');
  modal({
    title: 'Recovery codes',
    body: [
      h('p.muted', 'Each code signs you in once if you lose your phone. Keep them somewhere safe, such as a password manager. They are shown only now.'),
      h('pre.codes', text),
    ],
    actions: [
      { label: 'Download', onClick: () => { saveBlob(new Blob([`tossr recovery codes for ${state.user.username}\n\n${text}\n`], { type: 'text/plain' }), 'tossr-recovery-codes.txt'); return false; } },
      { label: 'Copy', onClick: () => { copyText(text, 'Codes'); return false; } },
      { label: 'Done', primary: true },
    ],
  });
}

function twoFactorView(u) {
  if (!u.totp_enabled) {
    return h('div', h('button.btn', { type: 'button', onclick: totpSetupDialog }, 'Set up'));
  }
  const left = u.recovery_left;
  return h('div.stack',
    h('p', h('span.badge.ok', 'On'), ' ', h('span.small.muted', `${plural(left, 'recovery code')} left`)),
    left <= 3 ? h('p.small', { style: { color: 'var(--warn)' } }, 'You are running out of recovery codes. Create new ones.') : null,
    h('div.row',
      h('button.btn', {
        type: 'button',
        onclick: async () => {
          const pw = await passwordPrompt('New recovery codes', 'Your current codes stop working.', 'Create codes');
          if (pw == null) return;
          try { const r = await api('POST', '/api/me/totp/recovery', { password: pw }); await loadStatus(); route(); recoveryCodesDialog(r.recovery_codes); } catch (e) { fail(e); }
        },
      }, 'New recovery codes'),
      h('button.btn.danger', {
        type: 'button',
        onclick: async () => {
          const pw = await passwordPrompt('Turn off two-factor sign-in?', 'Signing in will only need your password.', 'Turn off');
          if (pw == null) return;
          try { await api('POST', '/api/me/totp/disable', { password: pw }); await loadStatus(); toast('Two-factor sign-in is off'); route(); } catch (e) { fail(e); }
        },
      }, 'Turn off')));
}

async function totpSetupDialog() {
  let setup;
  try { setup = await api('POST', '/api/me/totp/setup'); } catch (e) { return fail(e); }
  const code = h('input.input', { autocomplete: 'one-time-code', inputmode: 'numeric', placeholder: '123456', maxlength: 8, required: true });
  const grouped = setup.secret.match(/.{1,4}/g).join(' ');
  modal({
    title: 'Set up two-factor sign-in',
    body: [
      h('p.muted', 'Scan this with an authenticator app (Aegis, 2FAS, Google Authenticator, 1Password, …), then enter the 6-digit code it shows.'),
      h('div.qr', { html: qrSvg(setup.uri) }),
      h('details.more', h('summary', 'Can’t scan it?'), h('div.stack', { style: { marginTop: '8px' } },
        h('p.small.muted', 'Enter this key in the app (time-based, 6 digits):'),
        h('div.linkbox', h('input.input', { value: grouped, readonly: true, 'data-select': 'no' }), h('button.btn', { type: 'button', onclick: () => copyText(setup.secret, 'Key') }, icon('copy'), 'Copy')))),
      field('Code', code),
    ],
    actions: [{ label: 'Cancel' }, {
      label: 'Turn on', primary: true, submit: true,
      onClick: async () => {
        const r = await api('POST', '/api/me/totp/enable', { code: code.value });
        await loadStatus();
        route();
        recoveryCodesDialog(r.recovery_codes);
      },
    }],
  });
}

function forcedPasswordPage() {
  document.title = 'Set a new password · tossr';
  shell = null;
  const cur = h('input.input', { type: 'password', autocomplete: 'current-password', required: true });
  const nw = h('input.input', { type: 'password', autocomplete: 'new-password', required: true });
  const nw2 = h('input.input', { type: 'password', autocomplete: 'new-password', required: true });
  const err = h('div.error-box.hidden');
  const form = h('form.stack', field('Current (temporary) password', cur), field('New password', nw), field('Repeat new password', nw2), err,
    h('button.btn.primary.block', { type: 'submit' }, 'Save and continue'));
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    err.classList.add('hidden');
    if (nw.value !== nw2.value) { err.textContent = 'The new passwords don’t match.'; err.classList.remove('hidden'); return; }
    try {
      await api('POST', '/api/me/password', { current: cur.value, new: nw.value });
      await loadStatus();
      navigate('/', true);
    } catch (ex) { err.textContent = ex.message; err.classList.remove('hidden'); }
  });
  replace(app, h('div.auth', h('div.card',
    h('div.brand', h('img', { src: '/favicon.svg', alt: '' }), 'tossr'),
    h('p.lead', 'Your password was reset. Choose a new one to continue.'),
    form,
    h('p.small', { style: { marginTop: '16px' } }, h('a', { href: '#', onclick: (e) => { e.preventDefault(); logout(); } }, 'Log out')))));
  cur.focus();
}

function credentialsDialog(title, username, password) {
  const text = `URL: ${baseURL()}\nUsername: ${username}\nTemporary password: ${password}`;
  modal({
    title,
    body: [
      h('p.muted', 'Shown only once.'),
      h('div.card.pad.mono', { style: { whiteSpace: 'pre-wrap', background: 'var(--surface-2)' } }, text),
    ],
    actions: [{ label: 'Done' }, { label: 'Copy', primary: true, onClick: () => { copyText(text, 'Credentials'); return false; } }],
  });
}

async function adminPage(tab = 'users') {
  const seq = routeSeq;
  if (!state.user.is_admin) return navigate('/', true);
  document.title = 'Administration · tossr';
  const [data, roles, checks] = await Promise.all([api('GET', '/api/admin/users'), api('GET', '/api/admin/roles'), api('GET', '/api/admin/security').catch(() => [])]);
  const warnings = checks.filter((c) => c.level === 'warn').length;
  if (!isCurrent(seq)) return;
  adminRoles = roles;
  const tabs = h('div.tabs',
    h(`a${tab === 'users' ? '.active' : ''}`, { href: '/admin', 'data-link': true }, icon('users'), 'Users', h('span.count', data.users.length)),
    h(`a${tab === 'roles' ? '.active' : ''}`, { href: '/admin/roles', 'data-link': true }, icon('shield'), 'Roles', h('span.count', roles.roles.length)),
    h(`a${tab === 'settings' ? '.active' : ''}`, { href: '/admin/settings', 'data-link': true }, icon('settings'), 'Server settings'),
    h(`a${tab === 'activity' ? '.active' : ''}`, { href: '/admin/activity', 'data-link': true }, icon('clock'), 'Activity'),
    h(`a${tab === 'security' ? '.active' : ''}`, { href: '/admin/security', 'data-link': true }, icon('lock'), 'Security',
      warnings ? h('span.count.warn', warnings) : null));
  const head = h('div.page-head',
    h('h1.grow', 'Administration'),
    tab === 'users' ? h('button.btn.primary', { onclick: () => userEditor(null, data.settings) }, icon('plus'), 'Add user') : null,
    tab === 'roles' ? h('button.btn.primary', { onclick: () => roleEditor(null) }, icon('plus'), 'New role') : null);
  state.activityDays = data.settings.activity_days;
  const view = {
    settings: () => serverSettingsView(data.settings),
    roles: () => rolesView(),
    activity: () => activityView('/api/admin/activity', { admin: true }),
    security: () => securityView(checks),
  }[tab] || (() => usersView(data));
  setMain(head, tabs, view());
}

function securityView(checks) {
  if (!checks.length) {
    return h('div.card', h('div.empty', h('h2', 'No problems found'), h('p', 'tossr checks its setup each time you open this page.')));
  }
  const order = { warn: 0, info: 1 };
  return h('div.stack', { style: { gap: '10px' } },
    [...checks].sort((a, b) => order[a.level] - order[b.level]).map((c) => h(`div.card.check.${c.level}`,
      h('div.row', { style: { alignItems: 'flex-start' } },
        h('span.ficon', icon(c.level === 'warn' ? 'shield' : 'check')),
        h('div.grow', h('div.title', c.title), h('p.small.muted', richText(c.detail)))))));
}

function usersView(data) {
  const me = state.user.id;
  const active = data.users.filter((u) => !u.disabled).length;
  const st = data.storage || {};
  const stat = (k, v) => h('div.stat', h('div.k', k), h('div.v', v));
  const where = [st.path, st.network ? st.fs.toUpperCase() + ' share' : null].filter(Boolean).join(' · ');
  const stats = h('div.card.stats',
    stat('Active users', [`${active}`, active !== data.users.length ? h('small', ` of ${data.users.length}`) : null]),
    stat('Stored', fmtSize(data.total_used)),
    st.total ? stat('Free on storage', [fmtSize(st.free), h('small', ` of ${fmtSize(st.total)}`)]) : null,
    h('div.stat.grow', { style: { minWidth: '200px' } }, h('div.k', 'Files stored in'), h('div.mono.ellipsis', { title: where, style: { marginTop: '3px' } }, where)));
  const down = st.available === false
    ? h('div.notice', h('b', 'File storage is unavailable. '), `Uploads and downloads are paused until ${st.path} is reachable again. If it is a network share, check that it is mounted.`)
    : null;

  const filter = h('input.input', { type: 'search', placeholder: 'Filter users' });
  const tbody = h('tbody');
  const render = () => {
    const q = filter.value.trim().toLowerCase();
    const list = data.users.filter((u) => !q || [u.username, u.display_name, u.email].some((x) => x.toLowerCase().includes(q)));
    replace(tbody, list.map((u) => userRow(u, me)));
    if (!list.length) tbody.append(h('tr', h('td', { colspan: 5 }, h('div.empty', { style: { padding: '24px' } }, 'No users match.'))));
  };
  filter.addEventListener('input', render);
  render();
  return h('div.stack', { style: { gap: '16px' } }, down, stats,
    h('div.row', h('div.search', { style: { width: '280px' } }, icon('search'), filter)),
    h('div.card', h('table.table',
      h('thead', h('tr', h('th', 'User'), h('th.hide-sm', 'Role'), h('th.hide-sm', 'Storage'), h('th.hide-sm', 'Last login'), h('th'))),
      tbody)));
}

function userRow(u, me) {
  const pct = u.quota ? Math.min(100, (u.used / u.quota) * 100) : 0;
  const status = [
    u.disabled ? h('span.badge.danger', 'Disabled') : null,
    u.must_change_password ? h('span.badge.warn', 'Must change password') : null,
    u.totp_enabled ? h('span.badge.tag', { title: 'Two-factor sign-in is on' }, '2FA') : null,
  ];
  return h(`tr${u.disabled ? '.dim' : ''}`,
    h('td', h('div.fname',
      h('div', { style: { minWidth: 0 } },
        h('div.row.wrap', { style: { gap: '6px' } }, h('span.label', displayName(u)), u.id === me ? h('span.faint.small', '(you)') : null, status),
        h('div.small.faint.ellipsis', `@${u.username}${u.email ? ' · ' + u.email : ''}`)))),
    h('td.hide-sm.small', { title: permText(u.perms, u.is_admin) }, u.is_admin ? 'Administrator' : (u.role || h('span.faint', 'no role'))),
    h('td.hide-sm', { style: { minWidth: '150px' } },
      h('div.small', fmtSize(u.used), h('span.faint', u.quota ? ` / ${fmtSize(u.quota)}` : ' · unlimited')),
      u.quota ? h(`div.meter${pct > 95 ? '.danger' : pct > 80 ? '.warn' : ''}`, { style: { margin: '4px 0 0' } }, h('div', { style: { width: pct + '%' } })) : null),
    h('td.hide-sm.small.muted', u.last_login_at ? timeAgo(u.last_login_at) : 'never', u.sessions ? h('div.faint', `${u.sessions} device${u.sessions > 1 ? 's' : ''}`) : null),
    h('td.actions', menuButton(() => userMenu(u, me))));
}

function userMenu(u, me) {
  const self = u.id === me;
  const patch = async (body, msg) => {
    try { await api('PATCH', `/api/admin/users/${u.id}`, body); toast(msg); route(); } catch (e) { fail(e); }
  };
  return [
    { icon: 'edit', label: 'Edit user', action: () => userEditor(u) },
    self ? null : {
      icon: 'key', label: 'Reset password',
      action: async () => {
        if (!(await confirmDialog(`Reset ${displayName(u)}’s password?`, 'They will be signed out and get a temporary password.', { danger: false, label: 'Reset' }))) return;
        try { const r = await api('POST', `/api/admin/users/${u.id}/reset-password`); credentialsDialog('Temporary password', u.username, r.password); route(); } catch (e) { fail(e); }
      },
    },
    self || u.must_change_password ? null : { icon: 'refresh', label: 'Require password change', action: () => patch({ must_change_password: true }, 'They’ll have to change it at next login') },
    { icon: 'monitor', label: 'Devices & sessions', action: () => sessionsDialog(u) },
    u.totp_enabled && !self ? {
      icon: 'lock', label: 'Turn off two-factor',
      action: async () => {
        if (!(await confirmDialog(`Turn off two-factor sign-in for ${displayName(u)}?`, 'Use this when they lost their phone and recovery codes. They can set it up again in Settings.', { label: 'Turn off' }))) return;
        try { await api('POST', `/api/admin/users/${u.id}/totp-reset`); toast('Two-factor sign-in turned off'); route(); } catch (e) { fail(e); }
      },
    } : null,
    { icon: 'clock', label: 'Activity', action: () => userActivityDialog(u) },
    '-',
    self ? null : u.is_admin
      ? { icon: 'user', label: 'Make member', action: () => patch({ is_admin: false }, `${u.username} is now a member`) }
      : { icon: 'shield', label: 'Make admin', action: () => patch({ is_admin: true }, `${u.username} is now an admin`) },
    self ? null : u.disabled
      ? { icon: 'check', label: 'Enable account', action: () => patch({ disabled: false }, 'Account enabled') }
      : {
        icon: 'ban', label: 'Disable account',
        action: async () => {
          if (!(await confirmDialog(`Disable ${displayName(u)}?`, 'They can’t log in; their drops and links stop working. Files are kept.', { label: 'Disable' }))) return;
          patch({ disabled: true }, 'Account disabled');
        },
      },
    self ? null : { icon: 'trash', label: 'Delete user', danger: true, action: () => deleteUserDialog(u) },
  ];
}

function userActivityDialog(u) {
  modal({ title: `Activity: ${displayName(u)}`, cls: 'wide', body: activityView(`/api/admin/activity?user=${encodeURIComponent(u.id)}`, { admin: true }) });
}

function deleteUserDialog(u) {
  const inp = h('input.input', { placeholder: u.username, autocomplete: 'off', 'data-select': 'no' });
  modal({
    title: `Delete ${displayName(u)}?`,
    body: [
      h('p.muted', `Permanently deletes ${u.files} file${u.files !== 1 ? 's' : ''} (${fmtSize(u.used)}), ${u.drops} drop${u.drops !== 1 ? 's' : ''} and ${u.shares} link${u.shares !== 1 ? 's' : ''}.`),
      field(`Type ${u.username} to confirm`, inp),
    ],
    actions: [{ label: 'Cancel' }, {
      label: 'Delete user', danger: true, submit: true,
      onClick: async () => {
        if (inp.value.trim() !== u.username) { toast('The username doesn’t match', 'error'); return false; }
        await api('DELETE', `/api/admin/users/${u.id}`);
        toast('User deleted'); route();
      },
    }],
  });
}

async function sessionsDialog(u) {
  const list = await api('GET', `/api/admin/users/${u.id}/sessions`).catch((e) => { fail(e); return null; });
  if (!list) return;
  modal({
    title: `Devices: ${displayName(u)}`,
    body: list.length ? h('div', list.map((s) => sessionRow(s))) : h('p.muted', 'Not signed in anywhere.'),
    actions: [{ label: 'Close' }, list.filter((s) => !s.current).length ? {
      label: 'Sign out everywhere', danger: true,
      onClick: async () => { const r = await api('DELETE', `/api/admin/users/${u.id}/sessions`); toast(`Signed out of ${r.revoked} session${r.revoked !== 1 ? 's' : ''}`); route(); },
    } : null].filter(Boolean),
  });
}

function userEditor(u, settings) {
  const isNew = !u;
  u = u || { username: '', display_name: '', email: '', is_admin: false, disabled: false, must_change_password: true, quota: (settings && settings.default_quota) || 0, role_id: adminRoles.default_role };
  const self = u.id === state.user.id;

  const username = h('input.input', { value: u.username, autocomplete: 'off', required: true, placeholder: 'e.g. anna' });
  const dname = h('input.input', { value: u.display_name, autocomplete: 'off', placeholder: 'e.g. Anna Kowalska' });
  const email = h('input.input', { type: 'email', value: u.email, autocomplete: 'off', placeholder: 'Optional' });
  const pw = h('input.input', { type: 'text', autocomplete: 'off', placeholder: isNew ? '' : 'Unchanged' });
  const gen = h('button.btn', { type: 'button', onclick: () => { pw.value = `${Math.random().toString(36).slice(2, 6)}-${Math.random().toString(36).slice(2, 6)}-${Math.random().toString(36).slice(2, 6)}`; } }, icon('refresh'), 'Generate');
  const mustChange = checkbox('Change at next login', u.must_change_password);

  const role = roleSelect(u.role_id || adminRoles.default_role, { admin: true, isAdmin: u.is_admin, disabled: self && u.is_admin });
  const roleHint = h('div.hint');
  const quota = sizeInput(u.quota, 'Unlimited');
  const disabled = isNew || self ? null : checkbox('Account disabled', u.disabled);

  const isAdmin = () => role.value === '@admin';
  const syncRole = () => {
    const r = adminRoles.roles.find((x) => x.id === role.value);
    roleHint.textContent = isAdmin() ? 'Can do everything, including managing users and server settings.' : r ? permText(r.perms) : '';
  };
  role.addEventListener('change', syncRole);
  syncRole();

  const body = [
    h('div.grid2', field('Username', username), field('Display name', dname), field('Email', email), field('Storage quota', quota)),
    field(isNew ? 'Password' : 'New password', h('div.inline-group', pw, gen)),
    mustChange,
    h('label.field', h('span', 'Role'), role, roleHint),
    disabled,
  ];

  modal({
    title: isNew ? 'Add user' : `Edit ${displayName(u)}`, cls: 'wide', body,
    actions: [{ label: 'Cancel' }, {
      label: isNew ? 'Create user' : 'Save changes', primary: true, submit: true,
      onClick: async () => {
        const payload = {
          username: username.value.trim(), display_name: dname.value, email: email.value.trim(),
          is_admin: isAdmin(), quota: quota.getBytes(),
          must_change_password: mustChange.querySelector('input').checked,
        };
        if (!isAdmin()) payload.role_id = role.value;
        if (isNew) {
          if (!pw.value) { toast('Enter or generate a password', 'error'); return false; }
          payload.password = pw.value;
          const created = await api('POST', '/api/admin/users', payload);
          toast('User created');
          route();
          credentialsDialog('User created', created.username, pw.value);
        } else {
          if (pw.value) payload.password = pw.value;
          if (disabled) payload.disabled = disabled.querySelector('input').checked;
          await api('PATCH', `/api/admin/users/${u.id}`, payload);
          toast('Saved');
          if (self) { await loadStatus(); shell = null; }
          route();
        }
      },
    }],
  });
}

function serverSettingsView(st) {
  const signup = checkbox('Allow public sign-up', st.signup);
  const baseUrl = h('input.input', { value: st.base_url, placeholder: location.origin });
  const dq = sizeInput(st.default_quota, 'Unlimited');
  const mfs = sizeInput(st.max_file_size, 'Unlimited');
  const chunk = sizeInput(st.chunk_size, '8');
  const par = h('input.input', { type: 'number', min: '1', max: '10', value: st.parallel_uploads });
  const days = h('input.input', { type: 'number', min: '1', max: '365', value: st.session_days });
  const actDays = h('input.input', { type: 'number', min: '1', max: '3650', value: st.activity_days });
  const defRole = roleSelect(adminRoles.default_role);
  const form = h('form',
    section('General', 'The public URL is used in copied links. Leave empty to use the address in the browser.',
      field('Public URL', baseUrl),
      h('div.grid2', field('Login lasts (days)', days), field('Keep activity (days)', actDays)),
      signup),
    section('Uploads', 'Keep the chunk size below your reverse proxy’s request body limit.',
      h('div.grid2',
        field('Max file size', mfs),
        field('Chunk size', chunk),
        field('Parallel uploads', par))),
    section('New users', 'Defaults for accounts created from now on.',
      h('div.grid2', field('Role', defRole), field('Default quota', dq))),
    h('section.section', h('div'), h('div', h('button.btn.primary', { type: 'submit' }, 'Save settings'))));
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    try {
      const saved = await api('PUT', '/api/admin/settings', {
        signup: signup.querySelector('input').checked, base_url: baseUrl.value.trim(),
        default_quota: dq.getBytes(), max_file_size: mfs.getBytes(),
        chunk_size: chunk.getBytes() || 8 << 20, parallel_uploads: +par.value || 3, session_days: +days.value || 30, activity_days: +actDays.value || 90,
        default_role: defRole.value,
      });
      Object.assign(state, { signup: saved.signup, baseURL: saved.base_url, chunkSize: saved.chunk_size, parallelUploads: saved.parallel_uploads });
      toast('Saved');
    } catch (ex) { fail(ex); }
  });
  return form;
}

// ---------------------------------------------------------------- public: drop upload page

function publicFrame(...children) {
  replace(app, h('div.public',
    h('a.brand', { href: '/' }, h('img', { src: '/favicon.svg', alt: '' }), h('span', 'tossr')),
    ...children,
));
}

function extOk(name, rules) {
  if (!rules) return true;
  const ext = '.' + (name.split('.').pop() || '').toLowerCase();
  const kind = fileKind(name);
  return rules.split(',').some((r) => {
    if (r.startsWith('.')) return ext === r;
    if (r.endsWith('/*')) return r.startsWith(kind + '/') || (r === 'text/*' && ['.txt', '.md', '.csv'].includes(ext));
    return false;
  });
}

async function publicDropPage(slug) {
  let info;
  try { info = await api('GET', `/api/p/drops/${encodeURIComponent(slug)}`); } catch (e) {
    return publicFrame(h('div.card.public-card', h('h1', 'Drop not found'), h('p.from', e.message)));
  }
  document.title = `${info.title} · tossr`;
  const card = h('div.card.public-card');
  publicFrame(card);
  const header = () => [
    h('h1', info.title),
    h('p.from', `Send files to ${info.owner}`),
    info.description ? h('p.descr', info.description) : null,
  ];
  if (info.closed) {
    card.append(...header(), h('p.notice', { style: { marginTop: '18px' } }, `This drop is closed: ${info.closed}`));
    return;
  }
  let password = '';
  if (info.password_required) {
    const pw = h('input.input', { type: 'password', placeholder: 'Password', autocomplete: 'off' });
    const err = h('div.error-box.hidden');
    const form = h('form.stack', { style: { marginTop: '20px' } }, field('This drop is password-protected', pw), err, h('button.btn.primary.lg', { type: 'submit' }, 'Continue'));
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      try {
        const r = await api('POST', `/api/p/drops/${encodeURIComponent(slug)}/unlock`, undefined, { 'X-Drop-Password': pw.value });
        password = pw.value; info.description = r.description;
        renderForm();
      } catch (ex) { err.textContent = ex.message; err.classList.remove('hidden'); }
    });
    replace(card, h('h1', info.title), h('p.from', `Send files to ${info.owner}`), form);
    pw.focus();
    return;
  }
  renderForm();

  function renderForm() {
    let picked = []; // {file, error}
    const chips = [];
    if (info.max_file_size) chips.push(h('span.badge', `Up to ${fmtSize(info.max_file_size)} per file`));
    if (info.max_files) chips.push(h('span.badge', `Max ${info.max_files} files`));
    if (info.remaining_bytes >= 0) chips.push(h('span.badge', `${fmtSize(info.remaining_bytes)} left`));
    if (info.allowed_types) chips.push(h('span.badge', info.allowed_types.split(',').join(' ')));
    if (info.expires_at) chips.push(h('span.badge', `Closes ${fmtDate(info.expires_at)}`));

    const name = h('input.input', { placeholder: info.require_name ? 'Required' : 'Optional', maxlength: 100, autocomplete: 'name' });
    const email = h('input.input', { type: 'email', placeholder: info.require_email ? 'Required' : 'Optional', maxlength: 200, autocomplete: 'email' });
    const msg = info.allow_message ? h('textarea.input', { placeholder: 'Optional message', rows: 2, maxlength: 2000 }) : null;
    const accept = (info.allowed_types || '').split(',').filter(Boolean).join(',');
    const listEl = h('div.pfiles');
    const err = h('div.error-box.hidden');
    const sendBtn = h('button.btn.primary.lg.block', { type: 'button', disabled: true }, h('span', 'Send files'));
    const dz = h('div.dropzone', { tabindex: 0, role: 'button' },
      h('strong', 'Drop files here'), h('span', 'or click to choose them'));

    const validate = (file) => {
      if (info.max_file_size && file.size > info.max_file_size) return `Too large (max ${fmtSize(info.max_file_size)})`;
      if (!extOk(file.name, info.allowed_types)) return 'File type not accepted';
      return '';
    };
    const addFiles = (files) => {
      for (const f of files) if (!picked.some((p) => p.file.name === f.name && p.file.size === f.size)) picked.push({ file: f, error: validate(f), loaded: 0 });
      renderList();
    };
    const total = () => picked.reduce((n, p) => n + p.file.size, 0);
    const renderList = () => {
      replace(listEl, ...picked.map((p) => {
        p.bar = h('div', { style: { width: '0%' } });
        return h(`div.pfile${p.error ? '.bad' : ''}`,
          fileIcon(p.file.name, p.file.type),
          h('div.grow', { style: { minWidth: 0 } },
            h('div.label.ellipsis', p.file.name),
            h('div.small.faint', p.error || fmtSize(p.file.size)),
            h('div.bar', p.bar)),
          h('button.btn.ghost.icon.sm', { type: 'button', title: 'Remove', onclick: () => { picked = picked.filter((x) => x !== p); renderList(); } }, icon('x')));
      }));
      let problem = '';
      if (picked.some((p) => p.error)) problem = 'Remove the files marked in red to continue.';
      else if (info.max_files && picked.length > info.max_files) problem = `You can send at most ${info.max_files} files.`;
      else if (info.remaining_bytes >= 0 && total() > info.remaining_bytes) problem = `These files are too large — only ${fmtSize(info.remaining_bytes)} of space left.`;
      err.textContent = problem; err.classList.toggle('hidden', !problem);
      sendBtn.disabled = !picked.length || !!problem;
      sendBtn.lastChild.textContent = picked.length ? `Send ${picked.length} file${picked.length > 1 ? 's' : ''} · ${fmtSize(total())}` : 'Send files';
    };

    dz.addEventListener('click', async () => addFiles(await pickFiles({ accept })));
    dz.addEventListener('keydown', async (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); addFiles(await pickFiles({ accept })); } });
    dz.addEventListener('dragover', (e) => { e.preventDefault(); dz.classList.add('over'); });
    dz.addEventListener('dragleave', () => dz.classList.remove('over'));
    dz.addEventListener('drop', async (e) => {
      e.preventDefault(); dz.classList.remove('over');
      const got = await filesFromDrop(e.dataTransfer);
      addFiles(got.map((g) => g.file));
    });

    sendBtn.addEventListener('click', send);

    const fields = [];
    fields.push(h('div.grid2', field(info.require_name ? 'Your name' : 'Your name (optional)', name), field(info.require_email ? 'Your email' : 'Email (optional)', email)));
    if (msg) fields.push(field('Message', msg));

    replace(card, ...header(), chips.length ? h('div.chips', chips) : null, privacyNote(info.privacy),
      h('div.stack', { style: { marginTop: '22px', gap: '14px' } }, dz, listEl, ...fields, err, sendBtn));

    async function send() {
      err.classList.add('hidden');
      sendBtn.disabled = true;
      dz.style.pointerEvents = 'none'; dz.style.opacity = '.5';
      let sub;
      try {
        sub = await api('POST', `/api/p/drops/${encodeURIComponent(slug)}/submissions`, {
          name: name.value, email: email.value, message: msg ? msg.value : '',
          files: picked.map((p) => ({ name: p.file.name, size: p.file.size })),
        }, info.password_required ? { 'X-Drop-Password': password } : {});
      } catch (e) {
        err.textContent = e.message; err.classList.remove('hidden');
        sendBtn.disabled = false; dz.style.pointerEvents = ''; dz.style.opacity = '';
        return;
      }
      // switch to progress view
      const bigBar = h('div');
      const status = h('div.small.muted', 'Starting…');
      listEl.querySelectorAll('.btn').forEach((b) => b.remove());
      replace(card, ...header(), h('div.stack', { style: { marginTop: '22px' } },
        h('div.row', h('h2.grow', 'Uploading…'), status), h('div.big-progress', bigBar), listEl));
      state.publicUploading = true;
      const totalBytes = total() || 1;
      const started = Date.now();
      const update = () => {
        const done = picked.reduce((n, p) => n + p.loaded, 0);
        bigBar.style.width = `${(done / totalBytes) * 100}%`;
        const secs = (Date.now() - started) / 1000;
        const rate = done / Math.max(secs, 0.1);
        status.textContent = `${fmtSize(done)} of ${fmtSize(totalBytes)}${secs > 2 ? ` · ${fmtSize(rate)}/s` : ''}`;
      };
      const failed = [];
      await pool(picked.map((p, i) => [p, sub.uploads[i]]), info.parallel_uploads || 3, async ([p, slot]) => {
        try {
          await uploadToSlot(slot, p.file, sub.chunk_size, (n) => { p.loaded = n; p.bar.style.width = `${p.file.size ? (n / p.file.size) * 100 : 100}%`; update(); }, () => false);
          p.loaded = p.file.size; p.bar.style.width = '100%'; update();
        } catch (e) { failed.push([p, e]); p.bar.parentElement.previousSibling.textContent = e.message; p.bar.parentElement.parentElement.parentElement.classList.add('bad'); }
      });
      state.publicUploading = false;
      try { await api('POST', `/api/p/submissions/${sub.submission_id}/finish`, undefined, { 'X-Submission-Token': sub.token }); } catch { /* ignore */ }
      const ok = picked.length - failed.length;
      replace(card, h('div.success',
        h('h1', ok ? 'Files sent' : 'Upload failed'),
        h('p.muted', { style: { marginTop: '6px' } }, ok ? `${ok} file${ok > 1 ? 's' : ''} delivered to ${info.owner}.` : 'Nothing could be uploaded.'),
        failed.length ? h('div.error-box', { style: { marginTop: '14px', textAlign: 'left' } }, failed.map(([p, e]) => h('div', `${p.file.name}: ${e.message}`))) : null,
        h('button.btn', { style: { marginTop: '20px' }, onclick: () => publicDropPage(slug) }, 'Send more files')));
    }
  }
}

// ---------------------------------------------------------------- public: share page

async function publicSharePage(token, key = '') {
  const t = encodeURIComponent(token);
  let info;
  try {
    info = await api('GET', `/api/p/shares/${t}${key ? `?k=${encodeURIComponent(key)}` : ''}`);
  } catch (e) {
    if (e.data && e.data.password_required) {
      const pw = h('input.input', { type: 'password', placeholder: 'Password' });
      const err = h('div.error-box.hidden');
      const form = h('form.stack', { style: { marginTop: '18px' } }, pw, err, h('button.btn.primary.lg', { type: 'submit' }, 'Unlock'));
      form.addEventListener('submit', async (ev) => {
        ev.preventDefault();
        try {
          const r = await api('POST', `/api/p/shares/${t}/unlock`, { password: pw.value });
          try { sessionStorage.setItem(`share:${token}`, r.key); } catch { /* ignore */ }
          publicSharePage(token, r.key);
        } catch (ex) { err.textContent = ex.message; err.classList.remove('hidden'); }
      });
      publicFrame(h('div.card.public-card', h('div.row', h('span.ficon.folder', icon('lock')), h('h1.grow.ellipsis', e.data.name || 'Protected')),
        h('p.from', 'This link is password-protected.'), form));
      pw.focus();
      return;
    }
    return publicFrame(h('div.card.public-card', h('h1', 'Link unavailable'), h('p.from', e.message)));
  }
  document.title = `${info.name} · tossr`;
  const q = key ? `?k=${encodeURIComponent(key)}` : '';
  const fileUrl = (f) => `/api/p/shares/${t}/files/${f.id}${q}`;
  const rows = info.files.map((f) => {
    const canPreview = previewKind(f);
    return h('div.pfile', fileThumb(f, `/api/p/shares/${t}/thumbs/${f.id}${q}`),
      h('div.grow', { style: { minWidth: 0 } }, h('div.label.ellipsis', { title: f.path || f.name }, f.path || f.name), h('div.small.faint', fmtSize(f.size))),
      canPreview ? h('button.btn.ghost.icon.sm', { title: 'Preview', onclick: () => previewDialog(f, fileUrl(f)) }, icon('eye')) : null,
      h('a.btn.sm', { href: fileUrl(f) }, icon('download'), h('span.hide-sm', 'Download')));
  });
  const single = info.type === 'file' && info.files[0];
  const meta = [`Shared by ${info.owner}`, `${info.files.length} file${info.files.length !== 1 ? 's' : ''}`, fmtSize(info.total_size)];
  if (info.expires_at) meta.push(timeLeft(info.expires_at));
  if (info.downloads_left > 0) meta.push(`${info.downloads_left} download${info.downloads_left !== 1 ? 's' : ''} left`);
  const uploader = info.allow_upload ? shareUploader(t, q, info, () => publicSharePage(token, key)) : null;
  publicFrame(h('div.card.public-card',
    h('div.row', single ? fileIcon(single.name, single.mime) : h('span.ficon.folder', icon('folder')), h('h1.grow', { style: { wordBreak: 'break-word' } }, info.name)),
    h('p.from', meta.join(' · ')),
    uploader,
    single && previewKind(single) === 'image' ? h('div.preview-box', { style: { marginTop: '18px' } }, h('img', { src: fileUrl(single) + (q ? '&' : '?') + 'inline=1', alt: single.name })) : null,
    h('div.stack', { style: { marginTop: '18px' } },
      single ? h('a.btn.primary.lg.block', { href: fileUrl(single) }, icon('download'), `Download · ${fmtSize(single.size)}`)
        : [info.files.length > 1 ? h('a.btn.primary.lg.block', { href: `/api/p/shares/${t}/zip${q}` }, icon('download'), `Download all as zip · ${fmtSize(info.total_size)}`) : null,
          info.files.length ? h('div.pfiles', rows) : h('p.muted', 'This folder is empty.')])));
}

// upload area on a folder link that accepts uploads
function shareUploader(t, q, info, done) {
  const status = h('div.small.muted');
  const bar = h('div');
  const progress = h('div.stack.hidden', { style: { gap: '6px' } }, h('div.big-progress', bar), status);
  const dz = h('div.dropzone', { tabindex: 0, role: 'button' },
    h('strong', 'Add files to this folder'),
    h('span', info.max_file_size ? `Drop them here or click to choose. Up to ${fmtSize(info.max_file_size)} per file.` : 'Drop them here or click to choose.'));
  let busy = false;
  async function send(entries) {
    if (busy || !entries.length) return;
    const tooBig = info.max_file_size ? entries.find((e) => e.file.size > info.max_file_size) : null;
    if (tooBig) return fail(new Error(`${tooBig.file.name} is larger than ${fmtSize(info.max_file_size)}`));
    busy = true; state.publicUploading = true;
    dz.classList.add('hidden'); progress.classList.remove('hidden');
    const total = entries.reduce((n, e) => n + e.file.size, 0) || 1;
    const loaded = entries.map(() => 0);
    const update = () => {
      const n = loaded.reduce((a, b) => a + b, 0);
      bar.style.width = `${(n / total) * 100}%`;
      status.textContent = `Uploading ${plural(entries.length, 'file')}: ${fmtSize(n)} of ${fmtSize(total)}`;
    };
    update();
    const failed = [];
    try {
      const res = await api('POST', `/api/p/shares/${t}/uploads${q}`, { files: entries.map((e) => ({ name: e.file.name, size: e.file.size, path: e.path })) });
      await pool(entries.map((e, i) => [e, res.uploads[i], i]), info.parallel_uploads || 3, async ([e, slot, i]) => {
        try {
          await uploadToSlot(slot, e.file, res.chunk_size, (n) => { loaded[i] = n; update(); }, () => false);
        } catch (err) { failed.push(`${e.file.name}: ${err.message}`); }
      });
    } catch (err) { failed.push(err.message); }
    state.publicUploading = false; busy = false;
    if (failed.length) {
      progress.replaceChildren(h('div.error-box', failed.map((f) => h('div', f))), h('button.btn', { type: 'button', onclick: done, style: { alignSelf: 'flex-start' } }, 'Back to the folder'));
    } else {
      toast(`${plural(entries.length, 'file')} uploaded`);
      done();
    }
  }
  dz.addEventListener('click', async () => send((await pickFiles()).map((file) => ({ file, path: '' }))));
  dz.addEventListener('keydown', async (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); send((await pickFiles()).map((file) => ({ file, path: '' }))); } });
  dz.addEventListener('dragover', (e) => { e.preventDefault(); dz.classList.add('over'); });
  dz.addEventListener('dragleave', () => dz.classList.remove('over'));
  dz.addEventListener('drop', async (e) => { e.preventDefault(); dz.classList.remove('over'); send(await filesFromDrop(e.dataTransfer)); });
  return h('div.stack', { style: { marginTop: '18px', gap: '8px' } }, dz, privacyNote(info.privacy), progress);
}

// ---------------------------------------------------------------- boot

(async () => {
  try {
    await loadStatus();
  } catch (e) {
    replace(app, h('div.auth', h('div.card', h('h2', 'Can’t reach the server'), h('p.muted', e.message))));
    return;
  }
  // restore share password keys for this tab
  const m = location.pathname.match(/^\/s\/([^/]+)/);
  if (m) {
    let k = '';
    try { k = sessionStorage.getItem(`share:${decodeURIComponent(m[1])}`) || ''; } catch { /* ignore */ }
    return publicSharePage(decodeURIComponent(m[1]), k);
  }
  route();
})();
