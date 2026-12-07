<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from '@/components/common/GroupBadge.vue'
import type { Group } from '@/types'

const props = defineProps<{
  ids: number[]
  groups: ReadonlyMap<number, Group>
  userRates?: Record<number, number>
  emptyLabel?: string
}>()
const { t } = useI18n()
const items = computed(() => props.ids.map((id) => ({ id, group: props.groups.get(id) })))
</script>

<template>
  <span v-if="items.length" class="flex min-w-0 flex-wrap items-center gap-1.5 text-left">
    <span v-for="({ id, group }, index) in items" :key="id" class="inline-flex max-w-full items-center gap-1">
      <GroupBadge
        v-if="group" :name="group.name" :platform="group.platform" :truncate="false"
        :subscription-type="group.subscription_type" :rate-multiplier="group.rate_multiplier" :user-rate-multiplier="userRates?.[id]"
        :peak-rate-enabled="group.peak_rate_enabled" :peak-start="group.peak_start" :peak-end="group.peak_end" :peak-rate-multiplier="group.peak_rate_multiplier"
      />
      <span v-else class="text-xs text-gray-500 dark:text-gray-400">{{ t('keys.groupById', { id }) }}</span>
      <span v-if="items.length > 1 && index === 0" class="text-xs font-medium text-gray-600 dark:text-gray-300">{{ t('keys.defaultGroup') }}</span>
    </span>
  </span>
  <span v-else class="text-sm text-gray-500 dark:text-gray-400">{{ emptyLabel ?? t('keys.noGroup') }}</span>
</template>
