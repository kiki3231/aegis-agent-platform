import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  plugins: [
    {
      name: 'normalize-html-line-endings',
      transformIndexHtml: {
        order: 'pre',
        handler: (html) => html.replace(/\r\n?/g, '\n'),
      },
    },
    react(),
    tailwindcss(),
  ],
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://localhost:8080',
      '/actuator': 'http://localhost:8080',
    },
  },
  build: {
    outDir: '../agent-admin/src/main/resources/static',
    emptyOutDir: true,
    sourcemap: false,
  },
});
