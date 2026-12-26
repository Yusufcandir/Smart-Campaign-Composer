<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import type { Campaign, Texts } from './api'

// mine kaydedilemeyen metin ve kanal seçimi, latest bu sırada başka yerde kaydedilen versiyondur.
const props = defineProps<{ draft: Texts; mine: Campaign['version']; latest: Campaign['version'] }>()
defineEmits<{ keep: []; take: [] }>()

const title = ref<HTMLElement>()
onMounted(() => title.value?.focus())

const sides = computed(() => [
  { name: 'Benim metnim', texts: props.draft, sms: props.mine.sms.enabled, email: props.mine.email.enabled },
  {
    name: 'Son versiyon',
    texts: { sms: props.latest.sms.body, email_subject: props.latest.email.subject, email_body: props.latest.email.body },
    sms: props.latest.sms.enabled,
    email: props.latest.email.enabled,
  },
])
const fields = [
  { key: 'sms', channel: 'sms', label: 'SMS' },
  { key: 'email_subject', channel: 'email', label: 'Email konusu' },
  { key: 'email_body', channel: 'email', label: 'Email metni' },
] as const
const differs = (key: keyof Texts) => sides.value[0].texts[key] !== sides.value[1].texts[key]
const channels = computed(() =>
  (['sms', 'email'] as const)
    .filter((c) => props.mine[c].enabled !== props.latest[c].enabled)
    .map((c) => {
      const name = c === 'sms' ? 'SMS' : 'email'
      return props.latest[c].enabled
        ? `Son versiyonda ${name} açılmış. Kendi metninizle devam ederseniz de açık kalır.`
        : `Son versiyonda ${name} kapatılmış. Kendi metninizle devam ederseniz kapalı kalır ve yazdığınız ${name} metni kaydedilmez.`
    }),
)
</script>

<template>
  <section class="conflict" aria-labelledby="conflict-title">
    <h2 id="conflict-title" ref="title" tabindex="-1">Kampanya başka bir yerde değiştirilmiş</h2>
    <p>Metniniz kaydedilmedi. Hangisiyle devam edileceğini seçin, iki metin birleştirilmez.</p>
    <p v-for="text in channels" :key="text" class="notice">{{ text }}</p>
    <div class="sides">
      <section v-for="side in sides" :key="side.name" class="side">
        <h3>{{ side.name }}</h3>
        <template v-for="f in fields" :key="f.key">
          <h4>{{ f.label }}{{ side[f.channel] ? '' : ' (kapalı)' }} <span v-if="differs(f.key)" class="tag warn">farklı</span></h4>
          <p :class="{ muted: !side[f.channel] }">{{ side.texts[f.key] }}</p>
        </template>
      </section>
    </div>
    <div class="actions">
      <button type="button" @click="$emit('keep')">Benim metnimle devam et</button>
      <button type="button" class="secondary" @click="$emit('take')">Son versiyonu al</button>
    </div>
  </section>
</template>
