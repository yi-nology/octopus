import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// dev 代理到本地 octopusd；build 产物输出 ../web/dist 供 go:embed
export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/healthz': 'http://127.0.0.1:8080',
    },
  },
  build: {
    outDir: '../web/dist',
    // 不清空目录：emptyOutDir 会物理删除 .gitkeep（web/dist 仅留它做 go:embed 锚点），
    // 旧 hash 产物残留无害（gitignored，Docker 阶段从干净上下文构建）
    emptyOutDir: false,
  },
})
