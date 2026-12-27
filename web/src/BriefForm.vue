<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { generate, type Audience, type Content, type Example, type GenerateEvent, type Texts } from './api'
import AudienceSummary from './AudienceSummary.vue'
import MessageTexts from './MessageTexts.vue'

export interface Generated {
  brief: string
  audience: Audience
  content: Content
  rewritten?: string // metin yeniden yazıldıysa sebebi; kaydedilmez
}

const props = defineProps<{ examples: Example[] }>()
const emit = defineEmits<{ generated: [Generated] }>()

const maxBrief = 2000
const emptyTexts = (): Texts => ({ sms: '', email_subject: '', email_body: '' })
const supported = computed(() => props.examples.filter((e) => !e.unsupported))
const unsupported = computed(() => props.examples.filter((e) => e.unsupported))

const brief = ref(sessionStorage.getItem('brief') ?? '')
const invalid = ref('')
watch(brief, (text) => {
  sessionStorage.setItem('brief', text)
  invalid.value = ''
})
// Sunucu gibi sayar: baştaki ve sondaki boşluklar hariç, emoji 1. length emojiyi 2 sayardı.
const length = computed(() => [...brief.value.trim()].length)

const busy = ref(false)
const stage = ref('')
const failure = ref('')
const audience = ref<Audience | null>(null)
const texts = reactive(emptyTexts())
let first: (Texts & { problem: string }) | undefined // reset'ten önceki metin

const input = ref<HTMLTextAreaElement>()
const button = ref<HTMLButtonElement>()
const result = ref<HTMLElement>()
defineExpose({ focus: () => input.value?.focus() })

function pick(text: string) {
  if (busy.value) return
  brief.value = text
  button.value?.focus()
}

async function submit() {
  if (busy.value) return // Claude çalışırken her istek ücretlidir
  if (length.value === 0) invalid.value = 'Önce bir brief yazın.'
  else if (length.value > maxBrief) invalid.value = `Brief en fazla ${count(maxBrief)} karakter olabilir. ${count(length.value - maxBrief)} karakter fazla.`
  if (invalid.value) return input.value?.focus()

  busy.value = true
  failure.value = ''
  audience.value = null
  first = undefined
  stage.value = 'Brief okunuyor, kitle seçiliyor…'
  await nextTick()
  // Dar ekranda sonuç formun altında, görünmeyen yerdedir.
  if (result.value!.getBoundingClientRect().top > innerHeight / 2) result.value!.scrollIntoView()
  const sent = brief.value.trim()
  const error = await generate(sent, (event) => show(event, sent))
  busy.value = false
  stage.value = ''
  Object.assign(texts, emptyTexts())
  if (error) failure.value = error
  else audience.value = null
}

function show(event: GenerateEvent, sent: string) {
  switch (event.name) {
    case 'segment':
      audience.value = event.data
      stage.value = `Kitle seçildi: ${count(event.data.recipients)} kişi. Metinler yazılıyor…`
      break
    case 'text':
      texts[event.data.field] += event.data.text
      break
    case 'reset':
      if (audience.value) first = { ...texts, problem: event.data.problem } // öncesinde kitle denenir, metin yoktur
      Object.assign(texts, emptyTexts())
      stage.value = event.data.reason
      break
    case 'content': {
      // İkinci deneme daha kötüyse sunucu ilk metni tutar; o zaman metin yeniden yazılmış sayılmaz.
      const kept = first && first.sms === event.data.sms && first.email_subject === event.data.email_subject && first.email_body === event.data.email_body
      emit('generated', { brief: sent, audience: audience.value!, content: event.data, rewritten: kept ? undefined : first?.problem })
    }
  }
}

const count = (n: number) => n.toLocaleString('tr-TR')
</script>

<template>
  <div class="start">
    <form novalidate @submit.prevent="submit">
      <h2><label for="brief">Kime, ne göndermek istiyorsunuz?</label></h2>
      <div class="composer">
        <textarea
          id="brief"
          ref="input"
          v-model="brief"
          rows="5"
          :readonly="busy"
          :aria-invalid="invalid !== ''"
          aria-describedby="brief-count brief-invalid"
        ></textarea>
        <p id="brief-invalid" class="invalid" role="alert">{{ invalid }}</p>
        <div class="send">
          <span id="brief-count" class="hint" :class="{ invalid: length > maxBrief }">{{ count(length) }} / {{ count(maxBrief) }}</span>
          <!-- disabled olsaydı klavye odağı kaybolurdu; ikinci basışı submit durdurur. -->
          <button ref="button" type="submit" :aria-disabled="busy">{{ busy ? 'Üretiliyor…' : 'Kampanya üret' }}</button>
        </div>
      </div>
    </form>

    <section ref="result" class="result" aria-label="Alıcının göreceği">
      <!-- Yalnızca aşamalar okunur. Akan metin bu bölgenin dışındadır, yoksa harf harf okunurdu.
           Bölge baştan sayfadadır, gizlenseydi ilk aşama okunmazdı. -->
      <div class="stage">
        <p role="status">{{ stage }}</p>
        <div role="alert">
          <p v-if="failure" class="notice error">{{ failure }}</p>
        </div>
      </div>
      <AudienceSummary v-show="busy || audience" :audience="audience" />
      <MessageTexts v-show="busy" :texts="texts" :streaming="busy" />
    </section>

    <!-- Üretimde yerini sonuç alır. -->
    <section v-if="supported.length" v-show="!busy" class="examples">
      <h3>Hazır brief'ler</h3>
      <ul>
        <li v-for="e in supported" :key="e.brief"><button type="button" :aria-disabled="busy" @click="pick(e.brief)">{{ e.brief }}</button></li>
      </ul>
    </section>
    <section v-if="unsupported.length" v-show="!busy" class="examples">
      <h3>Desteklenmeyen istek örneği</h3>
      <p class="muted">Bilerek hata verir. Seçilemeyen bir kitle istendiğinde ne olduğunu gösterir.</p>
      <ul>
        <li v-for="e in unsupported" :key="e.brief"><button type="button" :aria-disabled="busy" @click="pick(e.brief)">{{ e.brief }}</button></li>
      </ul>
    </section>
    <div v-show="!busy"><slot /></div>
  </div>
</template>
