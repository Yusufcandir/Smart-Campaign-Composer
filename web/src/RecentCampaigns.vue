<script setup lang="ts">
import { ref } from 'vue'
import { getCampaigns, type ListedCampaign } from './api'

defineEmits<{ open: [url: string] }>()

const campaigns = ref<ListedCampaign[]>([])
const failed = ref(false)
getCampaigns().then((list) => {
  if (list) campaigns.value = list
  else failed.value = true
})

// Tek satıra sığmayan kısım ekran okuyucuya da okunmasın diye kesilir; satırın sonunu CSS keser.
const short = (brief: string) => [...brief.replace(/\s+/g, ' ')].slice(0, 200).join('')

function state(c: ListedCampaign) {
  if (c.status === 'finished') return c.problems ? `Bitti, ${c.problems.toLocaleString('tr-TR')} mesaj sorunlu` : 'Gönderildi'
  return { draft: 'Onay bekliyor', queued: 'Sırada', sending: 'Gönderiliyor' }[c.status]
}
</script>

<template>
  <section v-if="failed || campaigns.length" class="examples recent">
    <h3>Son kampanyalar</h3>
    <p v-if="failed" class="muted">Liste okunamadı. Sayfayı yenileyince yeniden denenir.</p>
    <ul v-else>
      <li v-for="c in campaigns" :key="c.id">
        <a :href="`/campaigns/${c.id}`" @click.exact.prevent="$emit('open', `/campaigns/${c.id}`)">
          <b>Kampanya {{ c.id }}</b>
          <span class="cut">{{ short(c.brief) }}</span>
          <span class="tag" :class="{ good: c.status === 'finished' && !c.problems, warn: c.status === 'finished' && c.problems }">{{ state(c) }}</span>
        </a>
      </li>
    </ul>
  </section>
</template>
