import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  base: '/admin/',
  plugins: [vue()],
  build: {
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules'))
            return
          if (id.includes('echarts') || id.includes('zrender'))
            return 'vendor-echarts'
          if (id.includes('element-plus') || id.includes('@element-plus'))
            return 'vendor-element-plus'
          if (id.includes('/vue/') || id.includes('vue-router') || id.includes('pinia'))
            return 'vendor-vue'
          if (id.includes('axios'))
            return 'vendor-axios'
          return 'vendor'
        }
      }
    }
  },
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://localhost:8080', changeOrigin: true },
      '/health': 'http://localhost:8080',
      '/admin': 'http://localhost:8080'
    }
  }
})
