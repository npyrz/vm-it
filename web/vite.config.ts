import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// `npm run dev` talks to a vmit running on this computer:
//   go run ./cmd/vmit serve
const target = process.env.VMIT_DEV ?? 'http://127.0.0.1:8420'

export default defineConfig({
  base: './', // the desktop app serves the same files under /m/<id>/
  plugins: [react()],
  build: { target: 'es2022', emptyOutDir: true, chunkSizeWarningLimit: 900 },
  server: { proxy: { '/api': { target, ws: true, changeOrigin: false }, '/s/': target } },
})
