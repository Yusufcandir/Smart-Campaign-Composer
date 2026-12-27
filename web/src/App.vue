<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { getConfig, type Config } from './api'
import BriefForm, { type Generated } from './BriefForm.vue'
import CampaignPage from './CampaignPage.vue'
import RecentCampaigns from './RecentCampaigns.vue'

const config = ref<Config>()
const failed = ref(false)
const loading = ref(false)

async function load() {
  if (loading.value) return
  loading.value = true
  try {
    config.value = await getConfig()
    failed.value = false
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
load()

const path = ref(location.pathname)
const campaignID = computed(() => /^\/campaigns\/([^/]+)$/.exec(path.value)?.[1])
const generated = ref<Generated>()
const form = ref<InstanceType<typeof BriefForm>>()
const page = ref<InstanceType<typeof CampaignPage>>()

// Kaydedilmemiş değişiklik yoksa sormaz.
const mayLeave = (reason = '') => !page.value?.dirty || confirm(`${reason}Kaydedilmemiş değişiklik var, bu sayfadan çıkarsanız kaybolur. Çıkılsın mı?`)

async function showPath() {
  path.value = location.pathname
  await nextTick()
  if (!campaignID.value) form.value?.focus()
}
addEventListener('popstate', () => {
  if (mayLeave()) return showPath()
  // Adres çoktan değişti, geri konur. shortcut: ileri düğmesinin geçmişi kaybolur, router eklenirse düzelir
  history.pushState(null, '', path.value)
})

// Yeni adres geçmişe eklenir, tarayıcının geri düğmesi brief'e döner.
function go(to: string) {
  history.pushState(null, '', to)
  showPath()
}

function show(result: Generated) {
  generated.value = result
  // Üretim sürerken başka bir kampanya düzenleniyor olabilir.
  if (mayLeave(`Kampanya ${result.content.campaign_id} üretildi. `)) go(`/campaigns/${result.content.campaign_id}`)
}
</script>

<template>
  <header class="top">
    <h1>Smart Campaign Composer</h1>
    <!-- Bölge baştan sayfadadır, içi sonradan dolunca ekran okuyucu duyurur. -->
    <div role="status">
      <p v-if="config?.model === 'mock'" class="mode">
        <strong>Deneme modu:</strong> Claude kullanılmıyor. Metinler hazır örnektir, yalnızca hazır brief'lerle üretilir.
      </p>
    </div>
  </header>
  <main>
    <div role="alert">
      <div v-if="failed" class="notice error">
        <p>
          <strong>Sunucudan cevap alınamadı.</strong> Claude'un mu deneme modunun mu çalıştığı bilinmiyor. Uygulamanın
          açık olduğunu kontrol edip yeniden deneyin.
        </p>
        <button type="button" @click="load">{{ loading ? 'Deneniyor…' : 'Yeniden dene' }}</button>
      </div>
    </div>
    <CampaignPage
      v-if="campaignID"
      :id="campaignID"
      ref="page"
      :key="campaignID"
      :generated="String(generated?.content.campaign_id) === campaignID ? generated : undefined"
      @back="mayLeave() && go('/')"
    />
    <!-- v-show: başka adresteyken de brief ve süren üretim korunur. -->
    <BriefForm v-if="config" v-show="!campaignID" ref="form" :examples="config.examples" @generated="show">
      <!-- v-if: brief sayfasına her dönüşte liste yeniden okunur. -->
      <RecentCampaigns v-if="!campaignID" @open="go" />
    </BriefForm>
  </main>
</template>
