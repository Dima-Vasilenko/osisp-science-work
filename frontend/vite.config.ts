import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// The backend defaults to 127.0.0.1:8080. In development Vite proxies REST and
// WebSocket traffic there so the UI can be opened on http://localhost:5173.
const backend = process.env.LRM_BACKEND || 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': { target: backend, changeOrigin: true },
      '/ws': { target: backend, ws: true, changeOrigin: true },
    },
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
  },
})
