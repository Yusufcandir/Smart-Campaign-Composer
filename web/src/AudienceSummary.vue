<script setup lang="ts">
import type { Audience } from './api'

defineProps<{ audience: Audience | null }>()
const count = (n: number) => n.toLocaleString('tr-TR')
</script>

<template>
  <section class="audience">
    <h3>Kitle</h3>
    <template v-if="audience">
      <p>{{ audience.description }}</p>
      <p class="counts">
        <span><b>{{ count(audience.recipients) }}</b> kişi</span>
        <span><b>{{ count(audience.sms_recipients) }}</b> SMS alacak</span>
        <span><b>{{ count(audience.email_recipients) }}</b> email alacak</span>
      </p>
      <p v-for="warning in audience.warnings" :key="warning" class="notice">{{ warning }}</p>
    </template>
    <p v-else class="muted">Mesajı kimlerin alacağı burada görünecek.</p>
  </section>
</template>
