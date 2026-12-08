<template>
  <AppLayout>
    <div class="space-y-6">
      <div v-if="loading" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
      <template v-else-if="stats">
        <!-- Focal Hero Strip (Code XR 焦距梯度风格) -->
        <section class="user-hero">
          <div class="user-hero__copy">
            <span class="user-hero__badge">
              {{ t('dashboard.balance') }} · {{ t('common.available') }}
            </span>
            <div class="user-hero__kpis">
              <div v-if="!authStore.isSimpleMode">
                <span class="user-hero__label">{{ t('dashboard.balance') }}</span>
                <strong class="user-hero__value ui-num">${{ Number(user?.balance || 0).toFixed(2) }}</strong>
              </div>
              <div>
                <span class="user-hero__label">{{ t('dashboard.todayCost') }}</span>
                <strong class="user-hero__value ui-num">${{ Number(stats.today_actual_cost || 0).toFixed(4) }}</strong>
              </div>
              <div>
                <span class="user-hero__label">{{ t('dashboard.todayRequests') }}</span>
                <strong class="user-hero__value ui-num">{{ stats.today_requests || 0 }}</strong>
              </div>
            </div>
            <div class="user-hero__actions">
              <button type="button" class="user-hero__btn user-hero__btn--primary" @click="router.push('/keys')">
                {{ t('dashboard.createApiKey') }}
                <Icon name="arrowRight" size="xs" />
              </button>
              <button type="button" class="user-hero__btn user-hero__btn--ghost" @click="router.push('/usage')">
                {{ t('dashboard.viewUsage') }}
              </button>
              <button type="button" class="user-hero__btn user-hero__btn--ghost" @click="router.push({ path: '/model-plaza', query: { embedded: '1' } })">
                {{ t('nav.modelPlaza') }}
              </button>
            </div>
          </div>
        </section>

        <UserDashboardStats :stats="stats" :balance="user?.balance || 0" :is-simple="authStore.isSimpleMode" :platform-quotas="platformQuotas" />
        <UserDashboardCharts v-model:startDate="startDate" v-model:endDate="endDate" v-model:granularity="granularity" :loading="loadingCharts" :trend="trendData" :models="modelStats" @dateRangeChange="loadCharts" @granularityChange="loadCharts" @refresh="refreshAll" />
        <div class="grid grid-cols-1 gap-6 lg:grid-cols-3">
          <div class="lg:col-span-2"><UserDashboardRecentUsage :data="recentUsage" :loading="loadingUsage" /></div>
          <div class="lg:col-span-1"><UserDashboardQuickActions /></div>
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { usageAPI, type UserDashboardStats as UserStatsType } from '@/api/usage'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import type { UsageLog, TrendDataPoint, ModelStat, PlatformQuotaItem } from '@/types'
import { getMyPlatformQuotas } from '@/api/user'
import { formatDateLocalInput } from '@/utils/format'

const router = useRouter()
const { t } = useI18n()
const authStore = useAuthStore(); const user = computed(() => authStore.user)
const stats = ref<UserStatsType | null>(null); const loading = ref(false); const loadingUsage = ref(false); const loadingCharts = ref(false)
const trendData = ref<TrendDataPoint[]>([]); const modelStats = ref<ModelStat[]>([]); const recentUsage = ref<UsageLog[]>([])
const platformQuotas = ref<PlatformQuotaItem[] | null>(null)

const startDate = ref(formatDateLocalInput(new Date(Date.now() - 6 * 86400000))); const endDate = ref(formatDateLocalInput(new Date())); const granularity = ref('day')

const loadStats = async () => { loading.value = true; try { await authStore.refreshUser(); stats.value = await usageAPI.getDashboardStats() } catch (error) { console.error('Failed to load dashboard stats:', error) } finally { loading.value = false } }
const loadCharts = async () => { loadingCharts.value = true; try { const res = await Promise.all([usageAPI.getDashboardTrend({ start_date: startDate.value, end_date: endDate.value, granularity: granularity.value as any }), usageAPI.getDashboardModels({ start_date: startDate.value, end_date: endDate.value })]); trendData.value = res[0].trend || []; modelStats.value = res[1].models || [] } catch (error) { console.error('Failed to load charts:', error) } finally { loadingCharts.value = false } }
const loadRecent = async () => { loadingUsage.value = true; try { const res = await usageAPI.getByDateRange(startDate.value, endDate.value); recentUsage.value = res.items.slice(0, 5) } catch (error) { console.error('Failed to load recent usage:', error) } finally { loadingUsage.value = false } }
const loadPlatformQuotas = async () => { try { const data = await getMyPlatformQuotas(); platformQuotas.value = data.platform_quotas ?? [] } catch (error) { console.warn('Failed to load platform quotas:', error); platformQuotas.value = [] } }
const refreshAll = () => { loadStats(); loadCharts(); loadRecent(); loadPlatformQuotas() }

onMounted(() => { refreshAll() })
</script>

<style scoped>
.user-hero {
  position: relative;
  overflow: hidden;
  border-radius: var(--ui-r-2xl, 24px);
  padding: 22px 24px;
  color: #ffffff;
  background: linear-gradient(128deg, #0f766e 0%, #0369a1 54%, #4338ca 100%);
  box-shadow:
    inset 1px 1px 1px rgb(255 255 255 / 0.38),
    inset 0 -1px 1px rgb(0 0 0 / 0.14),
    0 20px 44px -22px rgb(13 148 136 / 0.58);
}

.user-hero__copy {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.user-hero__badge {
  display: inline-flex;
  align-items: center;
  align-self: flex-start;
  padding: 4px 12px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  background: rgb(255 255 255 / 0.16);
  border: 1px solid rgb(255 255 255 / 0.24);
  backdrop-filter: blur(8px);
}

.user-hero__kpis {
  display: flex;
  flex-wrap: wrap;
  gap: 18px 32px;
}

.user-hero__label {
  display: block;
  font-size: 11px;
  color: rgb(255 255 255 / 0.76);
}

.user-hero__value {
  display: block;
  margin-top: 2px;
  font-size: 26px;
  font-weight: 700;
  letter-spacing: -0.03em;
  line-height: 1.15;
}

.user-hero__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.user-hero__btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 14px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: transform 150ms var(--ui-ease-out), background-color 150ms ease;
}

.user-hero__btn:active {
  transform: scale(0.97);
}

.user-hero__btn--primary {
  background: #ffffff;
  color: #0f172a;
  box-shadow: 0 6px 16px -6px rgb(15 23 42 / 0.35);
}

.user-hero__btn--ghost {
  background: rgb(255 255 255 / 0.16);
  color: #ffffff;
  border: 1px solid rgb(255 255 255 / 0.24);
}
.user-hero__btn--ghost:hover {
  background: rgb(255 255 255 / 0.24);
}
</style>
