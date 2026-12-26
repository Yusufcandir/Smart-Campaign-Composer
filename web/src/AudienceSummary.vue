<script setup lang="ts">
import type { Audience } from './api'

defineProps<{ audience: Audience | null }>()
const count = (n: number) => n.toLocaleString('tr-TR')
</script>

<template>
  <section class="audience">
    <h3>Kitle</h3>
    <template v-if="audience">
      <p v-if="audience.everyone" class="notice"><strong>Bütün kullanıcılar seçildi.</strong> Kitle koşulu yok.</p>
      <p v-else>{{ audience.description }}</p>
      <p class="counts">
        <span><b>{{ count(audience.recipients) }}</b> kişi</span>
        <span v-if="audience.sms_recipients !== undefined"><b>{{ count(audience.sms_recipients) }}</b> SMS alacak</span>
        <span v-if="audience.email_recipients !== undefined"><b>{{ count(audience.email_recipients) }}</b> email alacak</span>
      </p>
      <p v-for="warning in audience.warnings" :key="warning" class="notice">{{ warning }}</p>
    </template>
    <p v-else class="muted">Mesajı kimlerin alacağı burada görünecek.</p>
  </section>
</template>
