<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { approveVersion, deleteCampaign, getCampaign, saveVersion, type Audience, type Campaign, type Edit, type Texts } from './api'
import AudienceSummary from './AudienceSummary.vue'
import type { Generated } from './BriefForm.vue'
import ConflictView from './ConflictView.vue'
import EditForm from './EditForm.vue'
import MessageTexts from './MessageTexts.vue'
import SendingPanel from './SendingPanel.vue'

// generated yalnızca kampanya bu sekmede üretildiyse vardır; sayfa yenilenince kaybolur.
const props = defineProps<{ id: string; generated?: Generated }>()
const emit = defineEmits<{ back: [] }>()

const title = ref<HTMLElement>()
const campaign = ref<Campaign>()
const loading = ref(false)
const failure = ref('')
const canRetry = ref(false)
const kind = ref('first') // iki kanal için tek örnek seçimi
const deleted = ref(false)
const fresh = computed(() => (deleted.value ? undefined : props.generated)) // silinen kampanyanın metni gösterilmez

async function load() {
  if (loading.value) return
  loading.value = true
  const result = await getCampaign(props.id)
  loading.value = false
  if ('campaign' in result) {
    campaign.value = result.campaign
    if (failure.value) title.value?.focus() // basılan düğme kayboldu, klavye buradan sürer
    failure.value = ''
  } else if (props.generated && !result.retry) showDeleted() // yeni üretilen kampanya ancak silindiyse bulunmaz
  else {
    failure.value = result.error
    canRetry.value = result.retry
  }
}
onMounted(() => {
  title.value?.focus() // ekran okuyucu sonucu duyurur, klavye buradan sürer
  load()
})

// showDeleted kampanya sunucuda artık yoksa çağrılır. Düzenlenen metin kopyalanabilsin diye ekranda kalır.
function showDeleted() {
  if (draft.value) {
    saveError.value = 'Kampanya silinmiş, değişikliğiniz kaydedilemedi. Metin size gerekiyorsa kopyalayın, sonra "Brief\'e dön" ile yeni bir kampanya üretin.'
    return
  }
  deleted.value = true
  campaign.value = undefined
  canRetry.value = false
  failure.value = 'Bu kampanya silinmiş. Onaylanmadığı için mesaj gönderilmedi. "Brief\'e dön" ile yeni bir kampanya üretebilirsiniz.'
  title.value?.focus() // basılan düğme kayboldu
}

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
const deleting = ref(false) // saving ile birlikte açılır, bütün işlemler durur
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
  else if (result.code === 'not_found') showDeleted()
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
    if (!result.retry) return showDeleted()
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
  if (deleting.value) return 'Kampanya silinirken onaylanamaz.'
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
  else if (answer.code === 'not_found') showDeleted()
  else saveError.value = answer.message
  approving.value = false
}

// settle onayın sonucunu kampanyayı okuyarak bulur. Onayı kendiliğinden yeniden göndermez.
async function settle(version: number, code: string) {
  const result = await getCampaign(props.id)
  if (!('campaign' in result)) {
    if (!result.retry) return showDeleted()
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

async function remove() {
  if (saving.value || approving.value) return
  if (!confirm(`Kampanya ${props.id} bütün versiyonlarıyla silinecek. Bu işlem geri alınamaz. Silinsin mi?`)) return
  saving.value = deleting.value = true
  saveError.value = message.value = ''
  const shown = campaign.value!.version.id
  const error = await deleteCampaign(props.id, shown)
  if (!error) emit('back')
  else if (error.code === 'not_found') showDeleted()
  else if (['unknown', 'stale_version', 'already_approved'].includes(error.code)) await checkDeleted(shown, error.code)
  else saveError.value = `Kampanya silinmedi. ${error.message}`
  saving.value = deleting.value = false
}

// checkDeleted silmenin sonucunu kampanyayı okuyarak bulur. Silmeyi kendiliğinden yeniden göndermez.
async function checkDeleted(version: number, code: string) {
  const result = await getCampaign(props.id)
  if ('campaign' in result) {
    if (result.campaign.approved) return show(result.campaign, 'Kampanya bu sırada onaylanmış, silinmedi. Onaylanan versiyon ve gönderim durumu gösteriliyor.')
    campaign.value = result.campaign
    if (result.campaign.version.id === version) saveError.value = 'Sunucudan cevap gelmedi, kampanya henüz silinmemiş görünüyor. Yeniden deneyin.'
    else {
      saveError.value = 'Kampanya başka bir yerde değiştirilmiş, silinmedi. Son versiyon gösteriliyor. Yine de silmek istiyorsanız kontrol edip yeniden silin.'
      title.value?.focus() // düğmede kalsaydı ikinci Enter görülmemiş versiyonu silmeye başlardı
    }
  } else if (!result.retry) {
    if (code === 'unknown') emit('back') // silinmiş, yalnızca cevabı gelmemiş
    else showDeleted()
  } else {
    saveError.value =
      {
        stale_version: 'Kampanya başka bir yerde değiştirilmiş, silinmedi. Son versiyon okunamadı, sayfayı yenileyin.',
        already_approved: 'Kampanya bu sırada onaylanmış, silinmedi. Son hâli okunamadı, sayfayı yenileyin.',
      }[code] ?? 'Sunucudan cevap gelmedi, kampanyanın silinip silinmediği bilinmiyor. Yeniden silebilirsiniz.'
  }
}

const audience = computed<Audience | undefined>(() => {
  const c = campaign.value
  if (!c) return fresh.value?.audience
  const p = c.preview
  return {
    description: c.version.audience,
    everyone: p?.everyone ?? false,
    recipients: p?.recipients ?? c.version.recipients, // kanalların sayısı kutularının yanındadır
    warnings: [], // önizlemenin uyarıları kitleninkileri de içerir
  }
})

const labels = { first: 'İsmi olan ilk alıcı', longest: 'En uzun metin', fallback: 'İsmi olmayanlar' }
type Kind = keyof typeof labels
// En az bir kanalda bulunan örnekler.
const kinds = computed(() => (Object.keys(labels) as Kind[]).filter((k) => preview.value?.examples.some((e) => e.kind === k)))
// Kimsenin ismi yoksa "first" örneği gelmez; o zaman sonuncusu, yani ismi olmayanların metni görünür.
const shownKind = computed(() => kinds.value.find((k) => k === kind.value) ?? kinds.value.at(-1))
// Seçilen örnek yalnızca bir kanalda olabilir; diğeri kendi son örneğini gösterir.
function pick(channel: Channel) {
  const examples = preview.value?.examples.filter((e) => e.channel === channel)
  return examples?.find((e) => e.kind === shownKind.value) ?? examples?.at(-1)
}
const example = computed(() => ({ sms: pick('sms'), email: pick('email') }))

// Önizleme varsa seçilen örnek; düzenlenirken yazılan metin; yoksa (kanal kapalı, onaylanmış, alıcısız) şablon görünür.
const texts = computed<Texts | undefined>(() => {
  if (!campaign.value) return fresh.value?.content
  if (draft.value) return draft.value
  const saved = savedTexts(campaign.value.version)
  return {
    sms: example.value.sms?.body ?? saved.sms,
    email_subject: example.value.email?.subject ?? saved.email_subject,
    email_body: example.value.email?.body ?? saved.email_body,
  }
})

const closed = computed(() => campaign.value && { sms: !campaign.value.version.sms.enabled, email: !campaign.value.version.email.enabled })
const warnings = computed(() => (campaign.value ? preview.value?.warnings : fresh.value?.content.warnings))

const sending = ref<InstanceType<typeof SendingPanel>>() // yalnızca onaydan sonra vardır
const state = computed(() => {
  if (campaign.value?.approved) return sending.value?.state ?? 'Onaylandı'
  if (!preview.value || conflict.value) return ''
  return blockers.value.length || !preview.value.approvable ? 'Onaylanamaz' : 'Onay bekliyor'
})

// Uzunluklar kayıtlı metne aittir. over olan satır ayrıntılar kapalıyken de görünür.
const lengths = computed(() => {
  const { sms, email, limits } = preview.value ?? {}
  const line = (name: string, got: { max_length: number; over_limit: number }, { limit }: { limit: number }) => ({
    text: `${name}: ${count(got.max_length)} / ${count(limit)} karakter`,
    over: got.over_limit > 0,
  })
  return {
    sms: sms && limits ? [line('En uzun SMS', sms, limits.sms)] : [],
    email: email && limits ? [line('En uzun konu', email.subject, limits.email_subject), line('En uzun gövde', email.body, limits.email_body)] : [],
  }
})
const template = (channel: Channel) => {
  const { sms, email } = campaign.value!.version
  return channel === 'sms' ? sms.body : email.subject + email.body
}

function nameless(fallback: number, template: string) {
  if (fallback) return `${count(fallback)} kişinin kullanılabilir ismi yok, "Değerli Müşterimiz" yazılacak.`
  return template.includes('{{first_name}}') ? 'İsmi olmayan alıcı yok.' : 'Metinde isim geçmiyor.'
}
const count = (n: number) => n.toLocaleString('tr-TR')
</script>

<template>
  <div class="columns">
    <div class="main">
      <div class="head">
        <p><a href="/" @click.exact.prevent="$emit('back')">Brief'e dön</a></p>
        <div class="title">
          <!-- Odak buraya gelince ekran okuyucu üretilen kampanyanın kaydedildiğini de okur. -->
          <h2 ref="title" tabindex="-1" :aria-describedby="fresh && 'saved'">Kampanya {{ id }}</h2>
          <span v-if="fresh" id="saved" hidden>Kaydedildi</span>
          <span v-if="state" class="tag" :class="{ good: ['Onaylandı', 'Gönderildi'].includes(state), warn: state === 'Bitti', bad: state === 'Onaylanamaz' }">{{ state }}</span>
          <p role="status" class="muted">{{ loading ? 'Önizleme yükleniyor…' : '' }}</p>
          <button v-if="preview && !draft" ref="editButton" type="button" class="secondary" :aria-disabled="saving || approving" @click="edit">Düzenle</button>
          <button v-if="preview && !draft" type="button" class="secondary" :aria-disabled="saving || approving" @click="remove">{{ deleting ? 'Siliniyor…' : 'Kampanyayı sil' }}</button>
        </div>
        <div role="alert">
          <div v-if="failure" class="notice error">
            <p>{{ failure }}</p>
            <button v-if="canRetry || fresh" type="button" :aria-disabled="loading" @click="load">Önizlemeyi yeniden yükle</button>
          </div>
        </div>
        <p v-if="campaign || fresh" class="brief">{{ campaign?.brief ?? fresh?.brief }}</p>
        <p v-if="fresh?.rewritten">{{ fresh.rewritten }} Metin bu yüzden bir kez yeniden yazıldı.</p>
      </div>

      <!-- Panelde değil: dar ekranda onay çubuğu her yerde durur, uyarı ondan önce görülmelidir. -->
      <section v-if="!conflict && warnings?.length" class="notice">
        <h3>Uyarılar</h3>
        <ul>
          <li v-for="warning in warnings" :key="warning">{{ warning }}</li>
        </ul>
      </section>

      <ConflictView
        v-if="conflict && campaign && draft"
        :draft="draft"
        :mine="campaign.version"
        :latest="conflict.version"
        @keep="keepMine"
        @take="show(conflict, 'Son versiyon gösteriliyor.')"
      />
      <EditForm
        v-else-if="campaign && preview && draft"
        v-model="draft"
        v-model:errors="errors"
        :limits="preview.limits"
        :closed="closed!"
        :busy="saving"
        :failure="saveError"
        @save="save(toEdit(campaign.version, draft), 'Değişiklik kaydedildi.')"
        @cancel="show(campaign, '')"
      />
      <section v-else-if="texts" class="result" aria-label="Alıcının göreceği">
        <!-- Yeri önizleme gelmeden ayrılır, üretimden sonra mesajlar aşağı kaymaz. -->
        <div v-if="!campaign || kinds.length" class="pick">
          <fieldset v-if="kinds.length">
            <legend>Mesajlar kime göre gösterilsin?</legend>
            <label v-for="k in kinds" :key="k"><input type="radio" name="example" :value="k" :checked="k === shownKind" @change="kind = k" />{{ labels[k] }}</label>
          </fieldset>
        </div>
        <MessageTexts :texts="texts" :closed="closed">
          <template v-for="c in ['sms', 'email'] as const" :key="c" #[c]>
            <template v-if="campaign && example[c] && preview?.[c]">
              <p v-if="example[c].kind !== shownKind" class="hint">Bu kanalda "{{ labels[shownKind!] }}" yok, "{{ labels[example[c].kind] }}" gösteriliyor.</p>
              <p v-for="l in lengths[c].filter((l) => l.over)" :key="l.text" class="invalid">{{ l.text }}</p>
              <details>
                <summary>Uzunluk ve isim ayrıntıları</summary>
                <ul class="facts">
                  <li>{{ nameless(preview[c].fallback, template(c)) }}</li>
                  <li v-for="l in lengths[c].filter((l) => !l.over)" :key="l.text">{{ l.text }}</li>
                  <li v-if="c === 'sms' && preview.sms">Kişi başına en çok {{ count(preview.sms.max_parts) }} parça, toplam {{ count(preview.sms.total_parts) }} parça (tahmini)</li>
                </ul>
                <p v-if="c === 'sms'" class="hint">Parça, uzun SMS'in operatörde bölündüğü birimdir; ş, ğ, ı gibi harfler geçince tek parçaya 160 yerine 70 karakter sığar.</p>
              </details>
            </template>
          </template>
        </MessageTexts>
      </section>
    </div>

    <div v-if="campaign || fresh" class="panel">
      <!-- Çakışmada yoktur: kişi sayıları eski versiyonundur. -->
      <div v-if="!conflict && audience" class="about">
        <SendingPanel v-if="campaign?.approved" :id="id" ref="sending" :approval="campaign.approved" />
        <AudienceSummary :audience="audience" />
        <fieldset v-if="campaign && preview" class="channels" aria-describedby="channel-note">
          <legend>Kanallar</legend>
          <label v-for="c in ['sms', 'email'] as const" :key="c">
            <input
              :id="`channel-${c}`"
              type="checkbox"
              :checked="campaign.version[c].enabled !== (pending === c)"
              :disabled="saving || approving || !!draft || onlyOpen(c)"
              @change="toggle(c)"
            />
            {{ names[c] }} <span class="muted">{{ preview[c] ? `${count(preview[c].recipients)} kişi` : 'kapalı' }}</span>
          </label>
          <p id="channel-note" class="hint">{{ channelNote }}</p>
        </fieldset>
      </div>

      <!-- Dar ekranda alta yapışır. Duyuru bölgeleri baştan sayfadadır, yoksa ekran okuyucu ilk mesajı okumaz. -->
      <div class="decision" :class="{ stuck: preview && !draft }">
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
              class="secondary"
              :aria-disabled="saving"
              @click="save(toEdit(campaign.version), 'Kitle yenilendi. Yeni önizlemeyi kontrol edip onaylayın.')"
            >
              Kitleyi yenile
            </button>
          </template>
        </section>
        <p role="status">{{ message }}</p>
        <div role="alert">
          <!-- Düzenlerken hata formdadır, "Kaydet"in yanında. -->
          <p v-if="saveError && !draft" class="notice error">{{ saveError }}</p>
        </div>
        <section v-if="preview" class="approve" aria-label="Onay">
          <button type="button" :aria-disabled="approving || !!approveNote" aria-describedby="approve-note" @click="approve">
            {{ approving ? 'Onaylanıyor…' : approveNote ? 'Onayla ve gönder' : `Onayla ve ${count(preview.messages)} mesajı gönder` }}
          </button>
          <p id="approve-note" class="hint">{{ approveNote || 'Gönderim hemen başlar ve geri alınamaz.' }}</p>
        </section>
      </div>
    </div>
  </div>
</template>
