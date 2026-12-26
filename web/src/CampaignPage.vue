<script setup lang="ts">
import { onMounted, ref } from 'vue'
import AudienceSummary from './AudienceSummary.vue'
import type { Generated } from './BriefForm.vue'
import MessageTexts from './MessageTexts.vue'

// generated yalnızca kampanya bu sekmede üretildiyse vardır; sayfa yenilenince kaybolur.
defineProps<{ id: string; generated?: Generated }>()
defineEmits<{ back: [] }>()

const title = ref<HTMLElement>()
onMounted(() => title.value?.focus()) // ekran okuyucu sonucu duyurur, klavye buradan sürer
</script>

<template>
  <div v-if="generated" class="columns">
    <div>
      <h2 ref="title" tabindex="-1">Kampanya {{ id }} kaydedildi</h2>
      <p class="brief">{{ generated.brief }}</p>
      <p v-for="warning in generated.content.warnings" :key="warning" class="notice">{{ warning }}</p>
      <p class="muted">Henüz hiçbir mesaj gönderilmedi. Önizleme, düzenleme ve onay ekranı henüz yok; bunlar şimdilik yalnızca API ile yapılıyor.</p>
      <p><a href="/" @click.exact.prevent="$emit('back')">Brief'e dön</a></p>
    </div>
    <section class="result" aria-label="Alıcının göreceği">
      <AudienceSummary :audience="generated.audience" />
      <MessageTexts :texts="generated.content" />
    </section>
  </div>
  <div v-else class="unavailable">
    <h2 ref="title" tabindex="-1">Kampanya {{ id }}</h2>
    <p>Kayıtlı kampanyaları gösteren ekran henüz yok. Bu kampanya üretildiyse kaydı silinmedi, şimdilik yalnızca API ile okunabiliyor.</p>
    <p><a href="/" @click.exact.prevent="$emit('back')">Brief'e dön</a></p>
  </div>
</template>
