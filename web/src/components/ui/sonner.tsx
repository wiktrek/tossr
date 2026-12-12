import { useEffect, useState, type CSSProperties } from 'react';
import { Toaster as Sonner, type ToasterProps } from 'sonner';

// follows tossr's own theme switch (data-theme on <html>), not the OS setting
function useDocTheme(): 'light' | 'dark' {
  const read = (): 'light' | 'dark' => (document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light');
  const [theme, setTheme] = useState(read);
  useEffect(() => {
    const mo = new MutationObserver(() => setTheme(read()));
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
    return () => mo.disconnect();
  }, []);
  return theme;
}

function Toaster(props: ToasterProps) {
  const theme = useDocTheme();
  return (
    <Sonner
      theme={theme}
      position="bottom-right"
      offset={{ bottom: 'calc(16px + var(--upanel-h, 0px))', right: 16 }}
      mobileOffset={{ bottom: 'calc(16px + var(--upanel-h, 0px))' }}
      gap={6}
      toastOptions={{
        classNames: {
          toast: '!rounded-md !px-3 !py-2 !text-[13px] !shadow-[0_6px_20px_rgba(0,0,0,.12)] !w-auto !max-w-[min(440px,calc(100vw-32px))]',
          error: '!text-destructive',
          icon: '!hidden',
        },
      }}
      style={{
        '--normal-bg': 'var(--surface)',
        '--normal-text': 'var(--text)',
        '--normal-border': 'var(--border-strong)',
        '--border-radius': 'var(--radius)',
      } as CSSProperties}
      {...props}
    />
  );
}

export { Toaster };
