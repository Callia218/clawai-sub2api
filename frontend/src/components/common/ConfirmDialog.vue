<template>
  <BaseDialog :show="show" :title="title" width="narrow" @close="handleCancel">
    <div class="space-y-4">
      <p class="break-words text-sm text-gray-600 dark:text-gray-400">{{ message }}</p>
      <slot></slot>
    </div>

    <template #footer>
      <div class="flex min-w-0 flex-wrap justify-end gap-3">
        <button
          @click="handleCancel"
          type="button"
          class="btn btn-secondary rounded-xl px-4 py-2 text-sm font-medium"
        >
          {{ cancelText }}
        </button>
        <button
          v-if="!holdToConfirm"
          @click="handleConfirm"
          type="button"
          :disabled="confirmDisabled"
          :class="[
            'btn rounded-xl px-4 py-2 text-sm font-medium text-white',
            danger ? 'btn-danger' : 'btn-primary'
          ]"
        >
          {{ confirmText }}
        </button>
        <button
          v-else
          type="button"
          :disabled="confirmDisabled"
          :data-holding="isHolding ? 'true' : 'false'"
          :aria-label="`${confirmText} (${holdHintText})`"
          :class="[
            'btn confirm-hold-btn relative overflow-hidden rounded-xl px-4 py-2 text-sm font-medium text-white select-none',
            danger ? 'btn-danger' : 'btn-primary',
            { 'is-holding': isHolding }
          ]"
          @pointerdown="startHold"
          @pointermove="cancelHoldOutside"
          @pointerup="cancelHold"
          @pointerleave="cancelHold"
          @pointercancel="cancelHold"
          @keydown.space.prevent="startHold"
          @keydown.enter.prevent="startHold"
          @keyup.space="cancelHold"
          @keyup.enter="cancelHold"
          @blur="cancelHold"
        >
          <span
            class="confirm-hold-fill pointer-events-none absolute inset-0 origin-left"
            :style="{ transform: `scaleX(${holdProgress / 100})` }"
            aria-hidden="true"
          />
          <span class="relative z-10 inline-flex items-center gap-1.5">
            <span>{{ isHolding ? holdingHintText : confirmText }}</span>
            <span class="text-xs opacity-80">({{ holdHintText }})</span>
          </span>
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from './BaseDialog.vue'

const { t } = useI18n()

interface Props {
  show: boolean
  title: string
  message: string
  confirmText?: string
  cancelText?: string
  danger?: boolean
  confirmDisabled?: boolean
  holdToConfirm?: boolean
  holdDurationMs?: number
}

interface Emits {
  (e: 'confirm'): void
  (e: 'cancel'): void
}

const props = withDefaults(defineProps<Props>(), {
  danger: false,
  holdToConfirm: false,
  holdDurationMs: 900
})

const confirmText = computed(() => props.confirmText || t('common.confirm'))
const cancelText = computed(() => props.cancelText || t('common.cancel'))
const holdHintText = computed(() => t('common.holdToConfirm'))
const holdingHintText = computed(() => t('common.holdingToConfirm'))

const emit = defineEmits<Emits>()

const isHolding = ref(false)
const holdProgress = ref(0)
let holdTimer: ReturnType<typeof setInterval> | undefined
let holdStartAt = 0

function clearHoldTimer() {
  if (holdTimer) {
    clearInterval(holdTimer)
    holdTimer = undefined
  }
}

function cancelHold() {
  clearHoldTimer()
  isHolding.value = false
  holdProgress.value = 0
}

function cancelHoldOutside(event: PointerEvent) {
  if (!isHolding.value) return
  const bounds = (event.currentTarget as HTMLButtonElement).getBoundingClientRect()
  if (event.clientX < bounds.left || event.clientX > bounds.right || event.clientY < bounds.top || event.clientY > bounds.bottom) {
    cancelHold()
  }
}

function startHold(event: PointerEvent | KeyboardEvent) {
  if (props.confirmDisabled || isHolding.value) return
  if ('button' in event ? event.button !== 0 : event.repeat) return

  const duration = Math.max(250, props.holdDurationMs)
  isHolding.value = true
  holdStartAt = Date.now()
  holdProgress.value = 0

  holdTimer = setInterval(() => {
    const elapsed = Date.now() - holdStartAt
    const pct = Math.min(100, (elapsed / duration) * 100)
    holdProgress.value = pct
    if (pct >= 100) {
      cancelHold()
      emit('confirm')
    }
  }, 16)
}

watch(
  () => props.show && !props.confirmDisabled,
  (canConfirm) => {
    if (!canConfirm) cancelHold()
  }
)

onBeforeUnmount(cancelHold)

const handleConfirm = () => {
  emit('confirm')
}

const handleCancel = () => {
  cancelHold()
  emit('cancel')
}
</script>

<style scoped>
.confirm-hold-btn {
  touch-action: none;
}

.confirm-hold-fill {
  background: linear-gradient(90deg, rgb(255 255 255 / 0.24) 0%, rgb(255 255 255 / 0.38) 100%);
  transition: transform 40ms linear;
}
</style>
