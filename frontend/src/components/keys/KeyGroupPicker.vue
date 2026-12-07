<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Group } from '@/types'
import { getKeyGroupProvider, type KeyGroupProvider } from '@/utils/keyGroupProviders'

const ids = defineModel<number[]>({ required: true })
const props = defineProps<{
  groups: ReadonlyMap<number, Group>
  userRates?: Record<number, number>
  provider?: KeyGroupProvider
  disabled?: boolean
}>()
const { t } = useI18n()
const search = ref('')
const selected = computed(() => ids.value.map((id) => ({ id, name: props.groups.get(id)?.name || t('keys.groupById', { id }) })))
const options = computed(() => {
  const query = search.value.trim().toLowerCase()
  return [...props.groups.values()].filter((group) =>
    (!props.provider || getKeyGroupProvider(group.platform) === props.provider) &&
    (!query || group.name.toLowerCase().includes(query) || group.description?.toLowerCase().includes(query))
  )
})

function remove(id: number) {
  ids.value = ids.value.filter((other) => other !== id)
}

function toggle(id: number) {
  if (ids.value.includes(id)) remove(id)
  else ids.value = [...ids.value, id]
}

function makeDefault(id: number) {
  ids.value = [id, ...ids.value.filter((other) => other !== id)]
}
</script>

<template>
  <fieldset class="min-w-0 space-y-2" :disabled="disabled">
    <legend class="input-label">{{ t('keys.groupLabel') }}</legend>
    <p class="input-hint">{{ t('keys.groupSelectionHint') }}</p>
    <!-- Keep the complete ordered selection visible, even when a provider or search hides an option. -->
    <ol v-if="selected.length" :aria-label="t('keys.selectedGroups')" class="max-h-36 space-y-1 overflow-y-auto">
      <li v-for="({ id, name }, index) in selected" :key="id" class="flex items-center gap-2 rounded-lg bg-gray-50 px-2 py-1 text-sm dark:bg-dark-700">
        <span class="min-w-0 flex-1 break-words font-medium">{{ name }}</span>
        <span v-if="index === 0" class="shrink-0 text-xs font-medium text-primary-700 dark:text-primary-300">{{ t('keys.defaultGroup') }}</span>
        <button v-else type="button" class="shrink-0 rounded px-1 py-1 text-xs text-primary-700 hover:underline dark:text-primary-300" :aria-label="t('keys.makeGroupDefault', { name })" @click="makeDefault(id)">
          {{ t('keys.makeDefault') }}
        </button>
        <button type="button" class="shrink-0 rounded p-1 text-gray-500 hover:bg-gray-200 dark:hover:bg-dark-600" :aria-label="t('keys.removeGroup', { name })" @click="remove(id)">
          <Icon name="x" size="sm" />
        </button>
      </li>
    </ol>
    <input v-model="search" type="search" class="input" :aria-label="t('keys.searchGroup')" :placeholder="t('keys.searchGroup')" @keydown.enter.prevent />
    <div class="max-h-48 space-y-0.5 overflow-y-auto overscroll-contain rounded-lg border border-gray-200 p-1 dark:border-dark-600">
      <label v-for="group in options" :key="group.id" class="flex cursor-pointer items-start gap-2 rounded-md px-2 py-2 text-sm hover:bg-gray-50 dark:hover:bg-dark-700">
        <input type="checkbox" class="checkbox mt-1 shrink-0" :value="group.id" :checked="ids.includes(group.id)" :aria-label="group.name" @change="toggle(group.id)" />
        <GroupOptionItem
          :name="group.name" :description="group.description" :platform="group.platform"
          :subscription-type="group.subscription_type" :rate-multiplier="group.rate_multiplier" :user-rate-multiplier="userRates?.[group.id]"
          :peak-rate-enabled="group.peak_rate_enabled" :peak-start="group.peak_start" :peak-end="group.peak_end" :peak-rate-multiplier="group.peak_rate_multiplier"
          :show-checkmark="false"
        />
      </label>
      <p v-if="!options.length" class="p-2 text-sm text-gray-500 dark:text-gray-400">
        {{ search.trim() ? t('keys.noGroupFound') : t('common.noGroupsAvailable') }}
      </p>
    </div>
  </fieldset>
</template>
