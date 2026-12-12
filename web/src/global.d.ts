// set by public/theme.js before the app loads
interface Window {
  tossrBoot?: Promise<Response>;
  tossrTheme?: {
    get(): 'system' | 'light' | 'dark';
    set(mode: 'system' | 'light' | 'dark'): void;
  };
}
