<script setup lang="ts">
import type { Texts } from './api'

defineProps<{ texts: Texts }>()
</script>

<!-- Kutuların yüksekliği sabittir, metin akarken sayfa oynamaz. Uzun metin kendi içinde kayar. -->
<template>
  <div class="texts">
    <section>
      <h3>SMS</h3>
      <div class="phone">
        <p class="phone-top">Marka adınız</p>
        <div class="phone-screen" role="group" aria-label="SMS metni" tabindex="0">
          <p v-if="texts.sms" class="bubble">{{ texts.sms }}</p>
          <p v-else class="muted">SMS burada görünecek.</p>
        </div>
      </div>
    </section>
    <section>
      <h3>Email</h3>
      <div class="mail">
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
    </section>
    <p class="muted hint"><code v-pre>{{first_name}}</code> yerine alıcının adı yazılır.</p>
  </div>
</template>
