import { writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig, type Plugin } from 'vite';

const target = process.env.TOSSR_URL || 'http://localhost:8080';

// The Go binary embeds dist/, so it must exist even before the first build.
const keepDist = (): Plugin => ({
  name: 'keep-dist',
  closeBundle() { writeFileSync(fileURLToPath(new URL('./dist/.gitkeep', import.meta.url)), ''); },
});

export default defineConfig({
  plugins: [react(), tailwindcss(), keepDist()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  build: { target: 'es2022', assetsDir: 'assets', sourcemap: false },
  server: {
    proxy: {
      '/api': { target, changeOrigin: true },
      '/dav': { target, changeOrigin: true },
    },
  },
});
