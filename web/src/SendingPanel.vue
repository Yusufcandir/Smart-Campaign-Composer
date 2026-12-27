<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { getStatus, type Approval, type ChannelStatus, type SendingStatus } from './api'

const props = defineProps<{ id: string; approval: Approval }>()

const status = ref<SendingStatus>() // ilk cevap gelene kadar yoktur
const failures = ref(0) // art arda alınamayan cevap
const updated = ref('')
const spoken = ref('') // yalnızca ekran okuyucuya

const open = (c: ChannelStatus) => c.waiting + c.sending + c.retrying
const problems = computed(() => status.value?.channels.reduce((n, c) => n + c.failed + c.uncertain + c.skipped, 0) ?? 0)
const has = (key: 'failed' | 'uncertain' | 'skipped') => status.value?.channels.some((c) => c[key])

const state = computed(() => {
  const s = status.value
  if (!s) return 'Onaylandı'
  if (s.finished) return problems.value ? 'Bitti' : 'Gönderildi'
  return s.channels.every((c) => c.waiting === c.total) ? 'Sırada' : 'Gönderiliyor'
})
const heading = computed(() => (state.value === 'Bitti' ? `Gönderim bitti, ${count(problems.value)} mesaj sorunlu` : state.value))
defineExpose({ state })

const note = computed(() => {
  if (failures.value) return updated.value ? `Güncellenemiyor, son bilgi ${updated.value}` : 'Gönderim durumu okunamadı, yeniden deneniyor.'
  return state.value === 'Sırada' ? 'Varsa önceki mesajlar bitince başlar.' : ''
})

const later = (seconds: number) => (seconds < 60 ? `${seconds} sn sonra` : `yaklaşık ${Math.round(seconds / 60)} dk sonra`)

// Süreler cevabın geldiği ana göredir; bağlantı kopukken yanlış olacakları için yazılmaz.
function wait(c: ChannelStatus) {
  if (failures.value || !open(c)) return ''
  if (c.paused_seconds) return `Hız sınırı doldu, ${later(c.paused_seconds)} devam eder`
  if (c.waiting || c.sending) return ''
  const when = c.next_retry_seconds ? later(c.next_retry_seconds) : 'birazdan'
  return c.retrying === 1 ? `1 mesaj ${when} yeniden denenecek` : `İlk yeniden deneme ${when}`
}

let timer = 0
let request: AbortController | undefined

function stop() {
  clearTimeout(timer)
  request?.abort()
  request = undefined
}

async function refresh() {
  stop() // aynı anda tek istek
  const current = (request = new AbortController())
  const answer = await getStatus(props.id, current.signal)
  if (request !== current) return // sekme gizlendi veya sayfadan çıkıldı
  const [before, lost] = [state.value, failures.value > 0]
  if (answer) {
    status.value = answer
    failures.value = 0
    updated.value = new Date().toLocaleTimeString('tr-TR')
  } else failures.value++

  const news = []
  if (lost && answer) news.push('Bağlantı geri geldi.')
  if (!lost && !answer) news.push('Bağlantı koptu, gönderim durumu güncellenemiyor.')
  if (state.value !== before && state.value !== 'Sırada') news.push(`${heading.value}.`)
  if (news.length) spoken.value = news.join(' ')

  if (!status.value?.finished) timer = window.setTimeout(refresh, [1000, 2000, 5000, 10_000][Math.min(failures.value, 3)])
}

function follow() {
  if (document.hidden) stop()
  else if (!status.value?.finished) refresh()
}
onMounted(() => {
  document.addEventListener('visibilitychange', follow)
  follow()
})
onUnmounted(() => {
  document.removeEventListener('visibilitychange', follow)
  stop()
})

const names = { sms: 'SMS', email: 'Email' }
const count = (n: number) => n.toLocaleString('tr-TR')
const sent = (c: ChannelStatus) => `${count(c.sent)} / ${count(c.total)} gönderildi`
const time = (iso: string) => new Date(iso).toLocaleString('tr-TR', { dateStyle: 'long', timeStyle: 'short' })
</script>

<template>
  <section class="approved" aria-labelledby="approved">
    <div>
      <h3 id="approved" tabindex="-1">{{ heading }}</h3>
      <p class="line" :class="{ late: failures }">{{ note }}</p>
      <p role="status" class="unseen">{{ spoken }}</p>
    </div>
    <template v-if="status">
      <div v-for="c in status.channels" :key="c.channel" class="channel">
        <p class="row"><b :id="`sent-${c.channel}`">{{ names[c.channel] }}</b> <span>{{ sent(c) }}</span></p>
        <progress :max="c.total" :value="c.sent" :aria-labelledby="`sent-${c.channel}`" :aria-valuetext="sent(c)"></progress>
        <p class="line late">{{ wait(c) }}</p>
        <dl>
          <!-- Yoldaki mesajın da sonucu bekleniyor; ayrı satır saniyede birkaç kez değişirdi. -->
          <dt>Bekleyen</dt>
          <dd>{{ count(c.waiting + c.sending) }}</dd>
          <dt>Tekrar denenecek</dt>
          <dd>{{ count(c.retrying) }}</dd>
          <dt>Başarısız</dt>
          <dd :class="{ invalid: c.failed }">{{ count(c.failed) }}</dd>
          <dt>Sonucu belirsiz</dt>
          <dd :class="{ late: c.uncertain }">{{ count(c.uncertain) }}</dd>
          <template v-if="c.skipped">
            <dt>İzni geri çekilen</dt>
            <dd class="late">{{ count(c.skipped) }}</dd>
          </template>
        </dl>
      </div>
      <ul v-if="state === 'Bitti'">
        <li v-if="has('failed')"><b>Başarısız</b> mesaj kesin olarak gitmedi.</li>
        <li v-if="has('uncertain')"><b>Sonucu belirsiz</b> mesaj gitmiş olabilir; aynı kişiye iki kez gitmesin diye yeniden gönderilmez.</li>
        <li v-if="has('skipped')"><b>İzni geri çekilen</b> kişiye onaydan sonra izni kalktığı için gönderilmedi.</li>
      </ul>
      <p class="hint">Onaylandı: {{ time(approval.approved_at) }}. Metinler artık değişmez.</p>
    </template>
    <template v-else>
      <p>{{ time(approval.approved_at) }}</p>
      <p><b>{{ count(approval.messages) }}</b> mesaj gönderim kuyruğuna yazıldı. Metinler artık değişmez.</p>
    </template>
  </section>
</template>
