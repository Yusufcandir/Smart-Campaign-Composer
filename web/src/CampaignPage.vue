<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { getCampaign, type Audience, type Campaign, type Texts } from './api'
import AudienceSummary from './AudienceSummary.vue'
import type { Generated } from './BriefForm.vue'
import ExamplePicker from './ExamplePicker.vue'
import MessageTexts from './MessageTexts.vue'

// generated yalnızca kampanya bu sekmede üretildiyse vardır; sayfa yenilenince kaybolur.
const props = defineProps<{ id: string; generated?: Generated }>()
defineEmits<{ back: [] }>()

const title = ref<HTMLElement>()
const campaign = ref<Campaign>()
const loading = ref(false)
const failure = ref('')
const canRetry = ref(false)
const smsKind = ref('first')
const emailKind = ref('first')

async function load() {
  if (loading.value) return
  loading.value = true
  const result = await getCampaign(props.id)
  loading.value = false
  if ('campaign' in result) {
    campaign.value = result.campaign
    if (failure.value) title.value?.focus() // basılan düğme kayboldu, klavye buradan sürer
    failure.value = ''
  } else {
    failure.value = result.error
    canRetry.value = result.retry
  }
}
onMounted(() => {
  title.value?.focus() // ekran okuyucu sonucu duyurur, klavye buradan sürer
  load()
})

const preview = computed(() => campaign.value?.preview)

const audience = computed<Audience | undefined>(() => {
  const c = campaign.value
  if (!c) return props.generated?.audience
  const p = c.preview
  return {
    description: c.version.audience,
    everyone: p?.everyone ?? false,
    recipients: p?.recipients ?? c.version.recipients,
    ...(p && { sms_recipients: p.sms?.recipients ?? 0, email_recipients: p.email?.recipients ?? 0 }),
    warnings: [], // önizlemenin uyarıları kitleninkileri de içerir
  }
})

// Önizleme varsa seçilen örnek, yoksa (onaylanmış, alıcısız veya henüz yüklenmemiş) şablon görünür.
const texts = computed<Texts | undefined>(() => {
  if (!campaign.value) return props.generated?.content
  const { sms, email } = campaign.value.version
  const pick = (channel: string, kind: string) => preview.value?.examples.find((e) => e.channel === channel && e.kind === kind)
  const smsExample = pick('sms', smsKind.value)
  const emailExample = pick('email', emailKind.value)
  return {
    sms: sms.enabled ? (smsExample?.body ?? sms.body) : '',
    email_subject: email.enabled ? (emailExample?.subject ?? email.subject) : '',
    email_body: email.enabled ? (emailExample?.body ?? email.body) : '',
  }
})

const closed = computed(() => campaign.value && { sms: !campaign.value.version.sms.enabled, email: !campaign.value.version.email.enabled })
const warnings = computed(() => (campaign.value ? preview.value?.warnings : props.generated?.content.warnings))

function nameless(fallback: number, template: string) {
  if (fallback) return `${count(fallback)} kişinin kullanılabilir ismi yok, "Değerli Müşterimiz" yazılacak.`
  return template.includes('{{first_name}}') ? 'İsmi olmayan alıcı yok.' : 'Metinde isim geçmiyor.'
}
const count = (n: number) => n.toLocaleString('tr-TR')
const time = (iso: string) => new Date(iso).toLocaleString('tr-TR', { dateStyle: 'long', timeStyle: 'short' })
</script>

<template>
  <div class="columns">
    <div>
      <div>
        <h2 ref="title" tabindex="-1">Kampanya {{ id }}{{ generated ? ' kaydedildi' : '' }}</h2>
        <p role="status" class="muted">{{ loading ? 'Önizleme yükleniyor…' : '' }}</p>
        <div role="alert">
          <div v-if="failure" class="notice error">
            <p>{{ failure }}</p>
            <button v-if="canRetry || generated" type="button" :aria-disabled="loading" @click="load">Önizlemeyi yeniden yükle</button>
          </div>
        </div>
      </div>
      <p v-if="campaign || generated" class="brief">{{ campaign?.brief ?? generated?.brief }}</p>

      <section v-if="campaign?.approved" class="approved">
        <h3>Onaylandı</h3>
        <p>{{ time(campaign.approved.approved_at) }}</p>
        <p><b>{{ count(campaign.approved.messages) }}</b> mesaj gönderim kuyruğuna yazıldı. Metinler artık değişmez.</p>
      </section>

      <section v-if="preview?.blockers.length" class="notice error">
        <h3>Bu kampanya onaylanamaz</h3>
        <ul>
          <li v-for="blocker in preview.blockers" :key="blocker">{{ blocker }}</li>
        </ul>
        <p v-if="campaign && !preview.current">
          Kaydedildiğinde {{ count(campaign.version.recipients) }} kişiydi, bugün {{ count(preview.recipients) }} kişi.
        </p>
      </section>
      <section v-if="warnings?.length" class="notice">
        <h3>Uyarılar</h3>
        <ul>
          <li v-for="warning in warnings" :key="warning">{{ warning }}</li>
        </ul>
      </section>
      <p v-if="generated?.rewritten">Metin bir kez yeniden yazıldı: {{ generated.rewritten }}</p>

      <p v-if="generated || preview" class="muted">
        <template v-if="preview">Şu anki hâliyle <b>{{ count(preview.messages) }}</b> mesaj. </template>
        <template v-if="!campaign?.approved">Henüz hiçbir mesaj gönderilmedi. Düzenleme ve onay şimdilik yalnızca API ile yapılıyor.</template>
      </p>
      <p><a href="/" @click.exact.prevent="$emit('back')">Brief'e dön</a></p>
    </div>

    <section v-if="texts && audience" class="result" aria-label="Alıcının göreceği">
      <AudienceSummary :audience="audience" />
      <MessageTexts :texts="texts" :closed="closed">
        <template v-if="campaign && preview?.sms?.recipients" #sms>
          <ExamplePicker v-model="smsKind" channel="sms" :examples="preview.examples" />
          <ul class="facts">
            <li>{{ nameless(preview.sms.fallback, campaign.version.sms.body) }}</li>
            <li :class="{ invalid: preview.sms.over_limit }">En uzun SMS: {{ count(preview.sms.max_length) }} / {{ count(preview.limits.sms.limit) }} karakter</li>
            <li>Kişi başına en çok {{ count(preview.sms.max_parts) }} parça, toplam {{ count(preview.sms.total_parts) }} parça (tahmini)</li>
          </ul>
          <p class="muted hint">Parça, uzun SMS'in operatörde bölündüğü birimdir; ş, ğ, ı gibi harfler geçince tek parçaya 160 yerine 70 karakter sığar.</p>
        </template>
        <template v-if="campaign && preview?.email?.recipients" #email>
          <ExamplePicker v-model="emailKind" channel="email" :examples="preview.examples" />
          <ul class="facts">
            <li>{{ nameless(preview.email.fallback, campaign.version.email.subject + campaign.version.email.body) }}</li>
            <li :class="{ invalid: preview.email.subject.over_limit }">En uzun konu: {{ count(preview.email.subject.max_length) }} / {{ count(preview.limits.email_subject.limit) }} karakter</li>
            <li :class="{ invalid: preview.email.body.over_limit }">En uzun gövde: {{ count(preview.email.body.max_length) }} / {{ count(preview.limits.email_body.limit) }} karakter</li>
          </ul>
        </template>
      </MessageTexts>
    </section>
  </div>
</template>
