import { qrPng, qrSvg } from '@/lib/qr';
import { saveBlob } from '@/lib/upload';
import { modal } from './dialogs';

export const QR = 'mx-auto w-[min(280px,100%)] [&_svg]:block [&_svg]:h-auto [&_svg]:w-full [&_svg]:rounded-sm';

// Loaded on demand: the QR encoder isn't needed until someone asks for a code.
export function qrDialog(url: string, name?: string) {
  const file = (name || 'link').replace(/[^\w.-]+/g, '-').replace(/^-|-$/g, '').toLowerCase() || 'link';
  const svg = qrSvg(url);
  modal({
    title: 'QR code',
    children: (
      <>
        <div className={QR} dangerouslySetInnerHTML={{ __html: svg }} />
        <p className="text-center font-mono text-sm break-all text-fg-2">{url}</p>
      </>
    ),
    actions: [
      { label: 'SVG', onClick: () => { saveBlob(new Blob([svg], { type: 'image/svg+xml' }), `${file}-qr.svg`); return false; } },
      { label: 'Download PNG', primary: true, onClick: async () => { saveBlob(await qrPng(url), `${file}-qr.png`); return false; } },
    ],
  });
}
