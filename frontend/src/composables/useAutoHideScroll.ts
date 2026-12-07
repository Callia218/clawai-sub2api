import { onBeforeUnmount, watch, type Ref } from 'vue'

/**
 * Adds `is-scrolling` to a scroll container while actively scrolling and removes
 * it after `idleMs` so scrollbars stay hidden at rest.
 */
export function useAutoHideScroll(
  target: Ref<HTMLElement | null>,
  idleMs = 900
) {
  let timer: ReturnType<typeof setTimeout> | undefined
  let boundEl: HTMLElement | null = null

  function handleScroll() {
    if (!boundEl) return
    boundEl.classList.add('is-scrolling')
    if (timer) clearTimeout(timer)
    timer = setTimeout(() => {
      boundEl?.classList.remove('is-scrolling')
      timer = undefined
    }, idleMs)
  }

  function unbind() {
    if (timer) {
      clearTimeout(timer)
      timer = undefined
    }
    if (boundEl) {
      boundEl.removeEventListener('scroll', handleScroll)
      boundEl.classList.remove('is-scrolling')
      boundEl = null
    }
  }

  watch(
    target,
    (el) => {
      if (el === boundEl) return
      unbind()
      if (!el) return
      boundEl = el
      boundEl.addEventListener('scroll', handleScroll, { passive: true })
    },
    { immediate: true, flush: 'post' }
  )

  onBeforeUnmount(unbind)
}
