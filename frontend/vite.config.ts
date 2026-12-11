import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    // Forward API calls to the Go backend once the UI stops using mock data.
    proxy: { '/api': 'http://localhost:8080' },
  },
})
