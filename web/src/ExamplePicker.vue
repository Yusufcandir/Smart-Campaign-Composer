<script setup lang="ts">
import type { Preview } from './api'

defineProps<{ channel: 'sms' | 'email'; examples: Preview['examples'] }>()
const kind = defineModel<string>({ required: true })
const labels = { first: 'İsmi olan ilk alıcı', longest: 'En uzun metin', fallback: 'İsmi olmayanlar' }
</script>

<template>
  <fieldset class="picker">
    <legend>{{ channel === 'sms' ? 'SMS' : 'Email' }} kime göre gösterilsin?</legend>
    <template v-for="e in examples" :key="e.channel + e.kind">
      <label v-if="e.channel === channel"><input v-model="kind" type="radio" :name="channel" :value="e.kind" /> {{ labels[e.kind] }}</label>
    </template>
  </fieldset>
</template>
