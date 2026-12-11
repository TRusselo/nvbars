import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

export default defineConfig({
  plugins: [svelte()],
  // `bun run dev` proxies the API to a locally running `nvbars --demo`.
  server: { proxy: { '/api': 'http://127.0.0.1:9800' } }
});
