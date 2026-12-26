<script setup lang="ts">
import type { Preview, Texts } from './api'
import MessageTexts from './MessageTexts.vue'

defineProps<{ limits: Preview['limits']; closed: { sms: boolean; email: boolean }; busy: boolean; failure: string }>()
const draft = defineModel<Texts>({ required: true })
const errors = defineModel<Record<string, string>>('errors', { required: true }) // anahtarı sunucunun alan adıdır
defineEmits<{ save: []; cancel: [] }>()

const fields = [
  { key: 'sms', name: 'sms.body', channel: 'sms', label: 'SMS metni', rows: 4 },
  { key: 'email_subject', name: 'email.subject', channel: 'email', label: 'Email konusu', rows: 0 },
  { key: 'email_body', name: 'email.body', channel: 'email', label: 'Email metni', rows: 9 },
] as const

// Sunucu gibi UTF-16 birimiyle sayar (emoji 2). Kayıttan sonraki max_length ile aynıdır.
function longest(text: string, name: number) {
  const parts = text.split('{{first_name}}')
  return parts.join('').length + (parts.length - 1) * name
}
const count = (n: number) => n.toLocaleString('tr-TR')
</script>

<!-- Metin alıcının göreceği kartın içinde yazılır, ayrı önizleme yoktur. Kapalı kanalın metni salt okunur. -->
<template>
  <form class="edit" aria-label="Metni düzenle" novalidate @submit.prevent="$emit('save')">
    <p v-if="!Object.values(draft).some((text) => text.includes('{{first_name}}'))" class="muted">
      İsim yazılmasını istediğiniz yere <code v-pre>{{first_name}}</code> ekleyin.
    </p>
    <MessageTexts :texts="draft" :closed="closed">
      <template v-for="c in (['sms', 'email'] as const).filter((c) => !closed[c])" :key="c" #[`${c}-text`]>
        <div class="fields">
          <div v-for="f in fields.filter((f) => f.channel === c)" :key="f.key">
            <label :for="f.name">{{ f.label }}</label>
            <component
              :is="f.rows ? 'textarea' : 'input'"
              :id="f.name"
              :value="draft[f.key]"
              :class="{ bubble: f.channel === 'sms' }"
              :rows="f.rows || undefined"
              :readonly="busy"
              :aria-invalid="f.name in errors"
              :aria-describedby="`${f.name}-error ${f.name}-count ${f.name}-over`"
              @input="(draft[f.key] = $event.target.value), delete errors[f.name]"
            />
            <p :id="`${f.name}-error`" class="invalid">{{ errors[f.name] }}</p>
            <p :id="`${f.name}-count`" class="hint" :class="{ invalid: longest(draft[f.key], limits[f.key].longest_name) > limits[f.key].limit }">
              En uzun isimle {{ count(longest(draft[f.key], limits[f.key].longest_name)) }} / {{ count(limits[f.key].limit) }} karakter
            </p>
            <!-- Sayı içermez: ekran okuyucu her harfte değil, sınır geçilince okur. -->
            <p :id="`${f.name}-over`" class="hint invalid" role="status">
              {{ longest(draft[f.key], limits[f.key].longest_name) > limits[f.key].limit ? 'Sınır aşıldı. Kaydedebilirsiniz ama kampanya bu metinle onaylanamaz.' : '' }}
            </p>
          </div>
        </div>
      </template>
    </MessageTexts>
    <div role="alert">
      <p v-if="failure" class="notice error">{{ failure }}</p>
    </div>
    <div class="actions">
      <button type="submit" :aria-disabled="busy">{{ busy ? 'Kaydediliyor…' : 'Kaydet' }}</button>
      <button type="button" class="secondary" :aria-disabled="busy" @click="busy || $emit('cancel')">Vazgeç</button>
    </div>
  </form>
</template>
