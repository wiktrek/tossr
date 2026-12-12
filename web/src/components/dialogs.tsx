import { Fragment, lazy, Suspense, useState, useSyncExternalStore, type FormEvent, type ReactNode } from 'react';
import { cn } from '@/lib/utils';
import { fail } from './common';

// ---- dialog host: dialogs are opened imperatively and rendered here

type Render = (close: () => void) => ReactNode;
let dialogs: { id: number; render: () => ReactNode }[] = [];
let nextId = 1;
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((l) => l());

export function openDialog(render: Render): () => void {
  const id = nextId++;
  const close = () => { dialogs = dialogs.filter((d) => d.id !== id); emit(); };
  dialogs = [...dialogs, { id, render: () => render(close) }];
  emit();
  return close;
}

export function DialogHost() {
  const list = useSyncExternalStore((l) => { listeners.add(l); return () => { listeners.delete(l); }; }, () => dialogs);
  return <>{list.map((d) => <Fragment key={d.id}>{d.render()}</Fragment>)}</>;
}

// ---- Modal: title, body and a row of actions, on top of the shadcn Dialog

const loadModalFrame = () => import('./modal-frame');
const ModalFrame = lazy(loadModalFrame);
// fetch the dialog chunk ahead of the first click
export const preloadModal = () => { void loadModalFrame().catch(() => {}); };

export interface ModalAction {
  label: ReactNode;
  primary?: boolean;
  danger?: boolean;
  submit?: boolean; // runs on Enter inside the form
  // return false to keep the dialog open; errors are shown as a toast and keep it open
  onClick?: () => unknown;
}

interface ModalProps {
  title: ReactNode;
  children?: ReactNode;
  actions?: ModalAction[];
  size?: 'wide' | 'preview';
  close: () => void;
  onClose?: () => void;
}

export function Modal({ title, children, actions = [], size, close, onClose }: ModalProps) {
  const [busy, setBusy] = useState<number | null>(null);
  const done = () => { close(); onClose?.(); };

  async function run(i: number) {
    const a = actions[i];
    if (!a.onClick) return done();
    setBusy(i);
    try {
      const r = await a.onClick();
      if (r !== false) done();
    } catch (err) { fail(err); } finally { setBusy(null); }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const i = actions.findIndex((a) => a.submit);
    if (i >= 0 && busy === null) void run(i);
  };

  const footer = actions.length > 0 && actions.map((a, i) => (
    <button
      key={i}
      type={a.submit ? 'submit' : 'button'}
      disabled={busy !== null}
      className={cn('btn', a.primary && 'primary', a.danger && 'danger solid')}
      onClick={a.submit ? undefined : () => run(i)}
    >
      {a.label}
    </button>
  ));

  return (
    <Suspense fallback={null}>
      <ModalFrame title={title} size={size} footer={footer} onDismiss={done} onSubmit={submit}>{children}</ModalFrame>
    </Suspense>
  );
}

export function modal(props: Omit<ModalProps, 'close'>) {
  return openDialog((close) => <Modal {...props} close={close} />);
}

// ---- common prompts

export function confirmDialog(title: string, text: ReactNode, { danger = true, label = 'Delete' } = {}): Promise<boolean> {
  return new Promise((resolve) => {
    let ok = false;
    modal({
      title,
      children: <p className="muted">{text}</p>,
      actions: [{ label: 'Cancel' }, { label, danger, primary: !danger, onClick: () => { ok = true; } }],
      onClose: () => resolve(ok),
    });
  });
}

function InputPrompt({ label, value, placeholder, type = 'text', autoComplete, text, onValue }: {
  label: string; value: string; placeholder?: string; type?: string; autoComplete?: string; text?: ReactNode; onValue: (v: string) => void;
}) {
  const [v, setV] = useState(value);
  return (
    <>
      {text ? <p className="muted">{text}</p> : null}
      <label className="field">
        <span>{label}</span>
        <input
          className="input" required type={type} value={v} placeholder={placeholder} autoComplete={autoComplete}
          onChange={(e) => { setV(e.target.value); onValue(e.target.value); }}
          // pre-select a file name without its extension
          ref={(el) => {
            if (!el || el.dataset.init) return;
            el.dataset.init = '1';
            const dot = value.lastIndexOf('.');
            if (dot > 0) requestAnimationFrame(() => el.setSelectionRange(0, dot));
          }}
        />
      </label>
    </>
  );
}

export function inputDialog(title: string, label: string, value = '', { action = 'Save', placeholder = '' } = {}): Promise<string | null> {
  return new Promise((resolve) => {
    let cur = value;
    let result: string | null = null;
    modal({
      title,
      children: <InputPrompt label={label} value={value} placeholder={placeholder} onValue={(v) => { cur = v; }} />,
      actions: [{ label: 'Cancel' }, { label: action, primary: true, submit: true, onClick: () => { result = cur.trim(); if (!result) return false; } }],
      onClose: () => resolve(result),
    });
  });
}

export function passwordPrompt(title: string, text: string, action: string): Promise<string | null> {
  return new Promise((resolve) => {
    let cur = '';
    let result: string | null = null;
    modal({
      title,
      children: <InputPrompt label="Your password" value="" type="password" autoComplete="current-password" text={text} onValue={(v) => { cur = v; }} />,
      actions: [{ label: 'Cancel' }, { label: action, primary: true, submit: true, onClick: () => { result = cur; if (!result) return false; } }],
      onClose: () => resolve(result),
    });
  });
}
