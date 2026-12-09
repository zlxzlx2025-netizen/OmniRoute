import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

const backend = 'http://127.0.0.1:9090'

export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    proxy: {
      '/api': backend,
      '/obs': backend,
      '/gw': backend,
      '/gwadmin': backend,
      '/sim': backend,
      '/loadgen': backend,
    },
  },
  build: {
    chunkSizeWarningLimit: 1500,
  },
})
