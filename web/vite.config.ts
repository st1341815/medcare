import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// 两种发行形态：
//   - 直接访问（TCP 端口）：base = "/"
//   - 飞牛统一网关：base = "/app/medcare-lite/"
// 由 VITE_BASE_PATH 控制，打包脚本构建网关版，`make web` 构建标准版。
export default defineConfig({
  base: process.env.VITE_BASE_PATH || '/',
  plugins: [vue()],
  server: {
    port: 3000,
    proxy: {
      '/api': { target: 'http://127.0.0.1:8913', changeOrigin: true },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
