<template>
  <!-- 后台内嵌形态:?embedded=1 且已登录,套完整后台布局 -->
  <AppLayout v-if="isEmbedded">
    <ModelPlazaContent :response="data" :loading="loading" :percent="percent" :error="loadFailed" embedded />
  </AppLayout>

  <!-- 独立形态:统一液态玻璃背景 + 导航条 -->
  <div v-else class="public-glass min-h-screen">
    <PublicBackdrop />
    <PlazaNavBar />
    <main class="relative z-10 mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8 lg:py-8">
      <ModelPlazaContent :response="data" :loading="loading" :percent="percent" :error="loadFailed" />
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import PublicBackdrop from '@/components/public/PublicBackdrop.vue'
import PlazaNavBar from '@/components/modelPlaza/PlazaNavBar.vue'
import '@/styles/public-glass.css'
import ModelPlazaContent from '@/components/modelPlaza/ModelPlazaContent.vue'
import { getModelPlaza, type ModelPlazaResponse } from '@/api/modelPlaza'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()

// embedded=1 但未登录(如转发的链接)自动降级为独立形态。
const isEmbedded = computed(() => route.query.embedded === '1' && authStore.isAuthenticated)

const data = ref<ModelPlazaResponse | null>(null)
const loading = ref(true)
const loadFailed = ref(false)
const percent = ref<number | null>(null)
const request = new AbortController()
onBeforeUnmount(() => request.abort())

onMounted(async () => {
  // 独立形态导航条需要站点名/Logo;有 __APP_CONFIG__ 注入时同步命中缓存。
  void appStore.fetchPublicSettings()
  try {
    data.value = await getModelPlaza({ signal: request.signal, onDownloadProgress: ({ loaded, total }) => {
      percent.value = total && total > 0 ? Math.min(100, Math.floor(100 * loaded / total)) : null
    } })
  } catch {
    if (!request.signal.aborted) loadFailed.value = true
  } finally {
    loading.value = false
  }
})
</script>
