import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [vue()],
  // Küçük dosyalar sayfaya gömülmesin; Content-Security-Policy data: adreslerine izin vermez.
  build: { assetsInlineLimit: 0 },
  test: { environment: 'jsdom', restoreMocks: true, unstubGlobals: true },
})
