<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { approveVersion, getCampaign, saveVersion, type Audience, type Campaign, type Edit, type Texts } from './api'
import AudienceSummary from './AudienceSummary.vue'
import type { Generated } from './BriefForm.vue'
import ConflictView from './ConflictView.vue'
import EditForm from './EditForm.vue'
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

type Channel = 'sms' | 'email'
type Version = Campaign['version']
const names = { sms: 'SMS', email: 'Email' }
const draft = ref<Texts>() // yalnızca düzenlenirken vardır
const conflict = ref<Campaign>() // düzenlerken başka yerde kaydedilen son versiyon
const saving = ref(false)
const pending = ref<Channel>() // açılıp kapatılması kaydedilen kanal
const saveError = ref('')
const errors = ref<Record<string, string>>({})
const message = ref('')
const editButton = ref<HTMLButtonElement>()
const approving = ref(false)
// refusal sunucunun onayı reddetme nedenidir; recipients yalnızca kitle değiştiyse vardır.
const refusal = ref<{ blockers: string[]; recipients?: number }>()
watch(campaign, () => (refusal.value = undefined), { flush: 'sync' }) // yeni okunan kampanya kendi engellerini taşır

const savedTexts = (v: Version): Texts => ({ sms: v.sms.body, email_subject: v.email.subject, email_body: v.email.body })
const toEdit = (v: Version, t = savedTexts(v)): Edit => ({
  sms: v.sms.enabled ? { body: t.sms } : null,
  email: v.email.enabled ? { subject: t.email_subject, body: t.email_body } : null,
})
const same = (a: Edit, b: Edit) => JSON.stringify(a) === JSON.stringify(b)

const dirty = computed(() => {
  const v = campaign.value?.version
  return !!v && !!draft.value && (!!conflict.value || !same(toEdit(v, draft.value), toEdit(v)))
})
defineExpose({ dirty })
const warnOnExit = (event: BeforeUnloadEvent) => {
  if (dirty.value) event.preventDefault()
}
addEventListener('beforeunload', warnOnExit)
onUnmounted(() => removeEventListener('beforeunload', warnOnExit))

// focus alanı kimliğiyle bulur; alan ancak ekran güncellenince vardır.
async function focus(id: string) {
  await nextTick()
  document.getElementById(id)?.focus()
}
const focusFirstField = () => focus(campaign.value!.version.sms.enabled ? 'sms.body' : 'email.subject')

function edit() {
  if (saving.value || approving.value) return
  draft.value = savedTexts(campaign.value!.version)
  message.value = saveError.value = ''
  focusFirstField()
}

async function show(c: Campaign, text: string) {
  campaign.value = c
  draft.value = conflict.value = undefined
  errors.value = {}
  message.value = text
  await nextTick()
  if (editButton.value) editButton.value.focus()
  else document.getElementById('approved')?.focus() // onaylanmış kampanyada düğme yoktur
}

// save başarısızsa nedeni yazar. Cevap gelmediyse kayıt yapılmış olabilir, son hâl sunucudan okunur.
async function save(request: Edit, done: string) {
  if (saving.value || approving.value) return
  saving.value = true
  saveError.value = message.value = ''
  errors.value = {}
  const base = campaign.value!.version.id
  const result = await saveVersion(props.id, base, request)
  if (!('code' in result)) await show(result, done)
  else if (['unknown', 'stale_version', 'already_approved'].includes(result.code)) await reconcile(request, base, result.message, done)
  else {
    saveError.value = result.message
    errors.value = result.fields ?? {}
    const first = ['sms.body', 'email.subject', 'email.body'].find((name) => name in errors.value)
    if (first) focus(first)
  }
  saving.value = false
}

async function reconcile(request: Edit, base: number, reason: string, done: string) {
  const result = await getCampaign(props.id)
  if (!('campaign' in result)) {
    saveError.value = `${reason} Son hâli de okunamadı, değişikliğin kaydedilip kaydedilmediği bilinmiyor. Yeniden deneyin.`
    return
  }
  const latest = result.campaign
  const saved = latest.version.id !== base && same(toEdit(latest.version), request)
  if (latest.approved) return show(latest, `Kampanya bu sırada onaylanmış, onaylanan versiyon gösteriliyor.${saved ? '' : ' Değişikliğiniz kaydedilmedi.'}`)
  if (saved) return show(latest, done)
  if (latest.version.id === base) saveError.value = `${reason} Değişiklik henüz kaydedilmemiş görünüyor, yeniden deneyin.`
  else if (draft.value) conflict.value = latest
  else {
    campaign.value = latest
    saveError.value = 'Kampanya başka bir yerde değiştirilmiş, son versiyon gösteriliyor.' + (pending.value ? ' Kanalı yeniden seçin.' : '')
  }
}

function keepMine() {
  const latest = conflict.value!
  const [mine, theirs] = [draft.value!, savedTexts(latest.version)]
  const { sms, email } = campaign.value!.version
  // Bende kapalı olan kanalı düzenlemedim, onun metni son versiyondan gelir.
  draft.value = {
    sms: sms.enabled ? mine.sms : theirs.sms,
    email_subject: email.enabled ? mine.email_subject : theirs.email_subject,
    email_body: email.enabled ? mine.email_body : theirs.email_body,
  }
  campaign.value = latest
  conflict.value = undefined
  focusFirstField()
}

async function toggle(channel: Channel) {
  const { version } = campaign.value!
  const open = !version[channel].enabled
  pending.value = channel
  await save(toEdit({ ...version, [channel]: { ...version[channel], enabled: open } }), `${names[channel]} ${open ? 'açıldı' : 'kapatıldı'}.`)
  pending.value = undefined
  focus(`channel-${channel}`) // kayıt sürerken kapalı kutu odağı kaybeder
}

const channelNote = computed(() => {
  const v = campaign.value!.version
  if (draft.value) return 'Metin düzenlenirken kanal değiştirilemez.'
  return v.sms.enabled && v.email.enabled ? '' : 'Son açık kanal kapatılamaz, en az biri açık kalmalı.'
})
const onlyOpen = (channel: Channel) => {
  const v = campaign.value!.version
  return v[channel].enabled && !v[channel === 'sms' ? 'email' : 'sms'].enabled
}

const blockers = computed(() => refusal.value?.blockers ?? preview.value?.blockers ?? [])
// Kitle versiyon kaydedildikten sonra değiştiyse bugünkü kişi sayısı.
const recipientsNow = computed(() => refusal.value?.recipients ?? (preview.value?.current === false ? preview.value.recipients : undefined))

// Boşsa ekrandaki versiyon onaylanabilir.
const approveNote = computed(() => {
  if (conflict.value) return 'Onaylamak için önce hangi metinle devam edeceğinizi seçin.'
  if (saving.value) return pending.value ? 'Kanal kaydedilirken onaylanamaz.' : 'Kaydedilirken onaylanamaz.'
  if (draft.value) return 'Metin düzenlenirken onaylanamaz. Önce kaydedin veya vazgeçin.'
  return blockers.value.length || !preview.value?.approvable ? 'Bu hâliyle onaylanamaz, nedeni yukarıda yazıyor.' : ''
})

async function approve() {
  if (approving.value || approveNote.value) return
  approving.value = true
  saveError.value = message.value = ''
  const shown = campaign.value!
  const answer = await approveVersion(props.id, shown.version.id)
  if (!('code' in answer)) {
    // Onay kesin; aşağıdaki okuma yavaş veya başarısız olsa da ekranda görünür.
    await show({ ...shown, approved: answer, preview: null }, '')
    const result = await getCampaign(props.id)
    if ('campaign' in result && result.campaign.approved) campaign.value = result.campaign
    else message.value = 'Kampanyanın son hâli yeniden okunamadı, gösterilen bilgiler onay cevabındandır.'
  } else if (answer.code === 'audience_changed' || answer.code === 'not_approvable') {
    const changed = 'Kitle önizlemeden sonra değişti. Ekrandaki sayılar ve örnekler eski kitleye ait.'
    refusal.value = { blockers: answer.blockers ?? [changed], recipients: answer.recipients }
    focus('blockers')
  } else if (['unknown', 'stale_version', 'already_approved'].includes(answer.code)) await settle(shown.version.id, answer.code)
  else saveError.value = answer.message
  approving.value = false
}

// settle onayın sonucunu kampanyayı okuyarak bulur. Onayı kendiliğinden yeniden göndermez.
async function settle(version: number, code: string) {
  const result = await getCampaign(props.id)
  if (!('campaign' in result)) {
    saveError.value = {
      stale_version: 'Kampanyanın daha yeni bir versiyonu var ama okunamadı. Onay yapılmadı, yeniden deneyin.',
      already_approved: 'Kampanya başka bir versiyonla onaylanmış ama okunamadı. Sayfayı yenileyin.',
    }[code] ?? 'Sunucudan cevap gelmedi, onayın yapılıp yapılmadığı bilinmiyor. Yeniden onaylayabilirsiniz, mesajlar iki kez yazılmaz.'
    return
  }
  const latest = result.campaign
  if (latest.approved) {
    return show(latest, latest.approved.version_id === version ? '' : 'Kampanya başka bir versiyonla onaylanmış, onaylanan versiyon gösteriliyor.')
  }
  campaign.value = latest
  if (latest.version.id === version) saveError.value = 'Sunucudan cevap gelmedi, kampanya henüz onaylanmamış görünüyor. Yeniden deneyin.'
  else {
    saveError.value = 'Kampanya başka bir yerde değiştirilmiş, son versiyon gösteriliyor. Kontrol edip yeniden onaylayın.'
    title.value?.focus() // düğmede kalsaydı ikinci Enter görülmemiş versiyonu onaylardı
  }
}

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

// Kimsenin ismi yoksa "first" örneği gelmez; o zaman sonuncusu, yani ismi olmayanların metni görünür.
function pick(channel: Channel, kind: string) {
  const examples = preview.value?.examples.filter((e) => e.channel === channel)
  return examples?.find((e) => e.kind === kind) ?? examples?.at(-1)
}
const smsExample = computed(() => pick('sms', smsKind.value))
const emailExample = computed(() => pick('email', emailKind.value))

// Önizleme varsa seçilen örnek; düzenlenirken yazılan metin; yoksa (kanal kapalı, onaylanmış, alıcısız) şablon görünür.
const texts = computed<Texts | undefined>(() => {
  if (!campaign.value) return props.generated?.content
  if (draft.value) return draft.value
  const saved = savedTexts(campaign.value.version)
  return {
    sms: smsExample.value?.body ?? saved.sms,
    email_subject: emailExample.value?.subject ?? saved.email_subject,
    email_body: emailExample.value?.body ?? saved.email_body,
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
        <h3 id="approved" tabindex="-1">Onaylandı</h3>
        <p>{{ time(campaign.approved.approved_at) }}</p>
        <p><b>{{ count(campaign.approved.messages) }}</b> mesaj gönderim kuyruğuna yazıldı. Metinler artık değişmez.</p>
      </section>

      <section v-if="!conflict && blockers.length" class="notice error">
        <h3 id="blockers" tabindex="-1">Bu kampanya onaylanamaz</h3>
        <ul>
          <li v-for="blocker in blockers" :key="blocker">{{ blocker }}</li>
        </ul>
        <template v-if="campaign && recipientsNow !== undefined">
          <p>Kaydedildiğinde {{ count(campaign.version.recipients) }} kişiydi, bugün {{ count(recipientsNow) }} kişi.</p>
          <button
            v-if="!draft"
            type="button"
            :aria-disabled="saving"
            @click="save(toEdit(campaign.version), 'Kitle yenilendi. Yeni önizlemeyi kontrol edip onaylayın.')"
          >
            Kitleyi yenile
          </button>
        </template>
      </section>
      <section v-if="!conflict && warnings?.length" class="notice">
        <h3>Uyarılar</h3>
        <ul>
          <li v-for="warning in warnings" :key="warning">{{ warning }}</li>
        </ul>
      </section>
      <p v-if="generated?.rewritten">Metin bir kez yeniden yazıldı: {{ generated.rewritten }}</p>

      <div v-if="campaign && !conflict && (preview || message)" class="work">
        <fieldset v-if="preview" class="channels" aria-describedby="channel-note">
          <legend>Kanallar</legend>
          <label v-for="c in ['sms', 'email'] as const" :key="c">
            <input
              :id="`channel-${c}`"
              type="checkbox"
              :checked="campaign.version[c].enabled !== (pending === c)"
              :disabled="saving || approving || !!draft || onlyOpen(c)"
              @change="toggle(c)"
            />
            {{ names[c] }}
          </label>
          <p id="channel-note" class="muted hint">{{ channelNote }}</p>
        </fieldset>
        <EditForm
          v-if="preview && draft"
          v-model="draft"
          v-model:errors="errors"
          :limits="preview.limits"
          :closed="closed!"
          :busy="saving"
          @save="save(toEdit(campaign.version, draft), 'Değişiklik kaydedildi.')"
          @cancel="show(campaign, '')"
        />
        <p v-else-if="preview"><button ref="editButton" type="button" class="secondary" :aria-disabled="saving || approving" @click="edit">Düzenle</button></p>
        <p role="status">{{ message }}</p>
        <div role="alert">
          <p v-if="saveError" class="notice error">{{ saveError }}</p>
        </div>
      </div>

      <section v-if="preview" class="approve" aria-label="Onay">
        <button type="button" :aria-disabled="approving || !!approveNote" aria-describedby="approve-note" @click="approve">
          {{ approving ? 'Onaylanıyor…' : approveNote ? 'Onayla ve gönder' : `Onayla ve ${count(preview.messages)} mesajı gönder` }}
        </button>
        <p id="approve-note" class="muted hint">{{ approveNote || 'Gönderim hemen başlar ve geri alınamaz.' }}</p>
      </section>
      <p><a href="/" @click.exact.prevent="$emit('back')">Brief'e dön</a></p>
    </div>

    <ConflictView
      v-if="conflict && campaign && draft"
      :draft="draft"
      :mine="campaign.version"
      :latest="conflict.version"
      @keep="keepMine"
      @take="show(conflict, 'Son versiyon gösteriliyor.')"
    />
    <section v-else-if="texts && audience" class="result" aria-label="Alıcının göreceği">
      <AudienceSummary :audience="audience" />
      <MessageTexts :texts="texts" :closed="closed">
        <template v-if="campaign && !draft && smsExample && preview?.sms" #sms>
          <ExamplePicker :model-value="smsExample.kind" @update:model-value="smsKind = $event" channel="sms" :examples="preview.examples" />
          <ul class="facts">
            <li>{{ nameless(preview.sms.fallback, campaign.version.sms.body) }}</li>
            <li :class="{ invalid: preview.sms.over_limit }">En uzun SMS: {{ count(preview.sms.max_length) }} / {{ count(preview.limits.sms.limit) }} karakter</li>
            <li>Kişi başına en çok {{ count(preview.sms.max_parts) }} parça, toplam {{ count(preview.sms.total_parts) }} parça (tahmini)</li>
          </ul>
          <p class="muted hint">Parça, uzun SMS'in operatörde bölündüğü birimdir; ş, ğ, ı gibi harfler geçince tek parçaya 160 yerine 70 karakter sığar.</p>
        </template>
        <template v-if="campaign && !draft && emailExample && preview?.email" #email>
          <ExamplePicker :model-value="emailExample.kind" @update:model-value="emailKind = $event" channel="email" :examples="preview.examples" />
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
