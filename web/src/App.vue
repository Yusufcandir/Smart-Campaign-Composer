<script setup lang="ts">
import { ref } from 'vue'
import { getConfig, type Config } from './api'

const config = ref<Config>()
const failed = ref(false)
const loading = ref(false)

async function load() {
  if (loading.value) return
  loading.value = true
  try {
    config.value = await getConfig()
    failed.value = false
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
load()
</script>

<template>
  <header class="top">
    <h1>Smart Campaign Composer</h1>
  </header>
  <main>
    <!-- Bölge baştan sayfadadır, içi sonradan dolunca ekran okuyucu duyurur. -->
    <div role="status">
      <p v-if="config?.model === 'mock'" class="notice">
        <strong>Deneme modu:</strong> Claude kullanılmıyor. Metinler hazır örnektir, yalnızca hazır brief'lerle üretilir.
      </p>
    </div>
    <div role="alert">
      <div v-if="failed" class="notice error">
        <p>
          <strong>Sunucudan cevap alınamadı.</strong> Claude'un mu deneme modunun mu çalıştığı bilinmiyor. Uygulamanın
          açık olduğunu kontrol edip yeniden dene.
        </p>
        <button type="button" @click="load">{{ loading ? 'Deneniyor…' : 'Yeniden dene' }}</button>
      </div>
    </div>
  </main>
</template>
