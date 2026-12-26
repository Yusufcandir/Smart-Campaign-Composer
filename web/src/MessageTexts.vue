<script setup lang="ts">
import { computed } from 'vue'
import type { Texts } from './api'

const props = defineProps<{ texts: Texts; closed?: { sms: boolean; email: boolean } }>()
const hasVariable = computed(() => (props.texts.sms + props.texts.email_subject + props.texts.email_body).includes('{{first_name}}'))
</script>

<!-- Kutuların yüksekliği sabittir, metin akarken sayfa oynamaz. Uzun metin kendi içinde kayar.
     Önizlemenin ayrıntıları kutunun altına gelir, yüklenince kutu yerinden oynamaz. -->
<template>
  <div class="texts">
    <section>
      <h3>SMS{{ closed?.sms ? ' kapalı' : '' }}</h3>
      <div class="phone" :class="{ closed: closed?.sms }">
        <p class="phone-top">Marka adınız</p>
        <div class="phone-screen" role="group" aria-label="SMS metni" tabindex="0">
          <p v-if="texts.sms" class="bubble">{{ texts.sms }}</p>
          <p v-else class="muted">SMS burada görünecek.</p>
        </div>
      </div>
      <p v-if="closed?.sms">Bu kanal kapalı, SMS gönderilmez.</p>
      <slot name="sms" />
    </section>
    <section>
      <h3>Email{{ closed?.email ? ' kapalı' : '' }}</h3>
      <div class="mail" :class="{ closed: closed?.email }">
        <!-- Gelen kutusundaki satır; aynı metin aşağıda olduğu için ekran okuyucu atlar. -->
        <div class="mail-row" aria-hidden="true">
          <span class="avatar">M</span>
          <span class="mail-line">
            <strong>Marka adınız</strong>
            <span class="mail-snippet">
              <b v-if="texts.email_subject">{{ texts.email_subject }}</b><span v-else class="muted">Konu</span> <span class="muted">{{ texts.email_body }}</span>
            </span>
          </span>
        </div>
        <div class="mail-open" role="group" aria-label="Email metni" tabindex="0">
          <h4 v-if="texts.email_subject">{{ texts.email_subject }}</h4>
          <p v-if="texts.email_body">{{ texts.email_body }}</p>
          <p v-if="!texts.email_subject && !texts.email_body" class="muted">Email burada görünecek.</p>
        </div>
      </div>
      <p v-if="closed?.email">Bu kanal kapalı, email gönderilmez.</p>
      <slot name="email" />
    </section>
    <p v-if="hasVariable" class="muted hint"><code v-pre>{{first_name}}</code> yerine alıcının adı yazılır.</p>
  </div>
</template>
