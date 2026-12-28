import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [vue()],
  // Küçük dosyalar sayfaya gömülmesin; Content-Security-Policy data: adreslerine izin vermez.
  build: { assetsInlineLimit: 0 },
  // Yavaş veya yoğun bilgisayarda varsayılan 5 saniye yetmiyor.
  test: { environment: 'jsdom', restoreMocks: true, unstubGlobals: true, testTimeout: 30_000 },
})
