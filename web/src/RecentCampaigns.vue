<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { getCampaigns, type ListedCampaign } from './api'

defineEmits<{ open: [url: string] }>()

const campaigns = ref<ListedCampaign[]>([])
const more = ref(false)
const reading = ref(false)
const failed = ref(false)
const box = ref<HTMLElement>()
const button = ref<HTMLElement>()

async function read() {
  if (reading.value) return
  reading.value = true
  failed.value = false
  const shown = campaigns.value.length
  const page = await getCampaigns(campaigns.value.at(-1)?.id)
  const focused = document.activeElement === button.value // kullanıcı bu sırada başka yere geçtiyse odağı alınmaz
  reading.value = false
  if (page) {
    campaigns.value.push(...page.campaigns)
    more.value = page.more
  } else failed.value = true
  await nextTick()
  if (!focused || !box.value) return
  if (failed.value) box.value.scrollTop = box.value.scrollHeight // hata düğmeyi görünen yerin altına iter
  else {
    // Düğme aşağı kayar veya kaybolur; odak onun yerine gelen ilk yeni satıra geçer. Kutu yalnızca satır tam görünsün diye kayar.
    const links = box.value.querySelectorAll('a')
    const link = links[Math.min(shown, links.length - 1)]
    link.focus({ preventScroll: true })
    link.scrollIntoView({ block: 'nearest' })
  }
}
read()

// Tek satıra sığmayan kısım ekran okuyucuya da okunmasın diye kesilir; satırın sonunu CSS keser.
const short = (brief: string) => [...brief.replace(/\s+/g, ' ')].slice(0, 200).join('')

function state(c: ListedCampaign) {
  if (c.status === 'finished') return c.problems ? `Bitti, ${c.problems.toLocaleString('tr-TR')} mesaj sorunlu` : 'Gönderildi'
  return { draft: 'Onay bekliyor', queued: 'Sırada', sending: 'Gönderiliyor' }[c.status]
}
</script>

<template>
  <section v-if="failed || campaigns.length" class="examples recent">
    <h3>Kampanyalar</h3>
    <p v-if="!campaigns.length" class="muted">Liste okunamadı. Sayfayı yenileyince yeniden denenir.</p>
    <ul v-else ref="box">
      <li v-for="c in campaigns" :key="c.id">
        <a :href="`/campaigns/${c.id}`" @click.exact.prevent="$emit('open', `/campaigns/${c.id}`)">
          <b>Kampanya {{ c.id }}</b>
          <span class="cut">{{ short(c.brief) }}</span>
          <span class="tag" :class="{ good: c.status === 'finished' && !c.problems, warn: c.status === 'finished' && c.problems }">{{ state(c) }}</span>
        </a>
      </li>
      <li v-if="more">
        <p v-if="failed" class="invalid" role="alert">Daha eskileri okunamadı. Yeniden deneyin.</p>
        <button ref="button" type="button" :aria-disabled="reading" @click="read">{{ reading ? 'Okunuyor…' : 'Daha eskileri göster' }}</button>
      </li>
    </ul>
  </section>
</template>
