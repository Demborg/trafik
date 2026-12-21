import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

export default defineConfig({
  plugins: [svelte()],
  base: '/trafik/',
  server: {
    proxy: {
      '/_prod_battery': {
        target: 'https://trafik-backend-489043292627.europe-north2.run.app',
        changeOrigin: true,
        rewrite: (path) => path.replace(/^\/_prod_battery/, '/battery'),
      },
      '/_prod_telemetry': {
        target: 'https://trafik-backend-489043292627.europe-north2.run.app',
        changeOrigin: true,
        rewrite: (path) => path.replace(/^\/_prod_telemetry/, '/telemetry'),
      },
    },
  },
})
