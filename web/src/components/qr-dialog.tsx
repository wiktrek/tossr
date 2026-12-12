import { qrPng, qrSvg } from '@/lib/qr';
import { saveBlob } from '@/lib/upload';
import { modal } from './dialogs';

// Loaded on demand: the QR encoder isn't needed until someone asks for a code.
export function qrDialog(url: string, name?: string) {
  const file = (name || 'link').replace(/[^\w.-]+/g, '-').replace(/^-|-$/g, '').toLowerCase() || 'link';
  const svg = qrSvg(url);
  modal({
    title: 'QR code',
    children: (
      <>
        <div className="qr" dangerouslySetInnerHTML={{ __html: svg }} />
        <p className="small muted mono" style={{ textAlign: 'center', wordBreak: 'break-all' }}>{url}</p>
      </>
    ),
    actions: [
      { label: 'SVG', onClick: () => { saveBlob(new Blob([svg], { type: 'image/svg+xml' }), `${file}-qr.svg`); return false; } },
      { label: 'Download PNG', primary: true, onClick: async () => { saveBlob(await qrPng(url), `${file}-qr.png`); return false; } },
    ],
  });
}

export { qrSvg };
