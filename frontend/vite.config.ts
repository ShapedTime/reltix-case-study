import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// The inbox API only accepts this origin (inbox.frontend_origin in
// backend/config.yml), so fail instead of moving to another port.
const server = { port: 5173, strictPort: true }

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server,
  preview: server,
  build: {
    rolldownOptions: {
      input: ['./index.html', './inbox.html', './inquiry.html'],
    },
  },
})
