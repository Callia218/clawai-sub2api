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

/**
 * Installs a capture-phase document scroll listener so any scrollable element
 * (modals, dropdowns, tables, drawers) reveals its scrollbar only while scrolling.
 */
export function installGlobalAutoHideScroll(idleMs = 900): () => void {
  if (typeof document === 'undefined') return () => {}

  const timers = new WeakMap<HTMLElement, ReturnType<typeof setTimeout>>()
  const activeElements = new Set<HTMLElement>()

  function onCaptureScroll(event: Event) {
    const target = event.target === document ? document.scrollingElement : event.target
    if (!(target instanceof HTMLElement)) return
    if (target.classList.contains('ui-no-scrollbar') || target.closest('.rail--collapsed')) return

    target.classList.add('is-scrolling')
    activeElements.add(target)

    const prevTimer = timers.get(target)
    if (prevTimer) clearTimeout(prevTimer)

    const nextTimer = setTimeout(() => {
      target.classList.remove('is-scrolling')
      timers.delete(target)
      activeElements.delete(target)
    }, idleMs)
    timers.set(target, nextTimer)
  }

  document.addEventListener('scroll', onCaptureScroll, { capture: true, passive: true })

  return () => {
    document.removeEventListener('scroll', onCaptureScroll, { capture: true })
    activeElements.forEach((el) => {
      const timer = timers.get(el)
      if (timer) clearTimeout(timer)
      timers.delete(el)
      el.classList.remove('is-scrolling')
    })
    activeElements.clear()
  }
}
