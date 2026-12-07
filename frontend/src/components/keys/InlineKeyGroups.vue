<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { keysAPI } from '@/api'
import Icon from '@/components/icons/Icon.vue'
import { useFloatingDropdown } from '@/composables/useFloatingDropdown'
import { useAppStore } from '@/stores/app'
import type { ApiKey, Group } from '@/types'
import { getKeyGroupIds, keyGroupBinding, sameKeyGroups } from '@/utils/keyGroups'
import KeyGroupBadges from './KeyGroupBadges.vue'
import KeyGroupPicker from './KeyGroupPicker.vue'

const props = defineProps<{ apiKey: ApiKey; groups: ReadonlyMap<number, Group>; userRates: Record<number, number> }>()
const emit = defineEmits<{ updated: [key: ApiKey] }>()
const { t } = useI18n()
const appStore = useAppStore()
const saved = computed(() => getKeyGroupIds(props.apiKey))
const draft = ref<number[]>([])
const saving = ref(false)
const error = ref('')
const { isOpen, containerRef, triggerRef, panelRef, panelStyle, open, close } = useFloatingDropdown({
  width: 380, maxHeight: 480, focusPanelOnOpen: true,
  onClose: () => { draft.value = []; error.value = '' },
})
const canSave = computed(() => !saving.value && draft.value.length > 0 && !sameKeyGroups(saved.value, draft.value))

function toggle() {
  if (saving.value) return
  if (isOpen.value) return close(true)
  draft.value = [...saved.value]
  open()
}

async function save() {
  if (!canSave.value) return
  saving.value = true
  error.value = ''
  try {
    const updated = await keysAPI.update(props.apiKey.id, keyGroupBinding(draft.value))
    close(true)
    emit('updated', updated)
    appStore.showSuccess(t('keys.groupChangedSuccess'))
  } catch (cause) {
    const message = (cause as { message?: string } | null)?.message || t('keys.failedToChangeGroup')
    // Keep a retryable draft visible. If the user dismissed the panel, keep no hidden edits.
    if (isOpen.value) error.value = message
    else appStore.showError(message)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div ref="containerRef">
    <button
      ref="triggerRef" type="button" class="-mx-2 -my-1 flex max-w-full items-center gap-2 rounded-lg px-2 py-1 hover:bg-gray-100 dark:hover:bg-dark-700"
      :title="t('keys.clickToChangeGroup')" aria-haspopup="dialog" :aria-expanded="isOpen" :disabled="saving" @click="toggle"
    >
      <KeyGroupBadges :ids="saved" :groups="groups" :user-rates="userRates" />
      <Icon name="chevronDown" size="sm" class="shrink-0 text-gray-400" />
    </button>
    <Teleport to="body">
      <div
        v-if="isOpen" ref="panelRef" :style="panelStyle" role="dialog" :aria-label="t('keys.clickToChangeGroup')" tabindex="-1"
        class="flex min-w-0 flex-col overflow-hidden rounded-xl bg-white shadow-lg ring-1 ring-black/5 dark:bg-dark-800 dark:ring-white/10"
      >
        <div class="min-h-0 overflow-y-auto overscroll-contain p-3">
          <KeyGroupPicker v-model="draft" :groups="groups" :user-rates="userRates" :disabled="saving" />
        </div>
        <div class="shrink-0 space-y-2 border-t border-gray-100 p-2 dark:border-dark-700">
          <p v-if="error" role="alert" class="break-words px-1 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="saving" @click="close(true)">{{ t('common.cancel') }}</button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!canSave" @click="save">{{ saving ? t('keys.saving') : t('common.save') }}</button>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>
