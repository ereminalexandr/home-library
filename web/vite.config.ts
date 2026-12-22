import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// В разработке (npm run dev) запросы к /api и /auth уходят на кластер или локальные сервисы.
// Адрес задаётся переменной: API_TARGET=http://192.168.1.50 npm run dev
const target = process.env.API_TARGET ?? 'http://192.168.1.50'

export default defineConfig({
  plugins: [react()],
  server: {
    host: true,
    proxy: {
      '/api': { target, changeOrigin: true },
      '/auth': { target, changeOrigin: true },
    },
  },
})
