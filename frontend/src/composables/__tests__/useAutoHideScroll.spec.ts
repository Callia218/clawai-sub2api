import { defineComponent, nextTick, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { installGlobalAutoHideScroll, useAutoHideScroll } from '../useAutoHideScroll'

const Host = defineComponent({
  setup() {
    const elRef = ref<HTMLElement | null>(null)
    useAutoHideScroll(elRef, 500)
    return { elRef }
  },
  template: '<div ref="elRef" class="ui-scroll" />',
})

describe('useAutoHideScroll', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('adds is-scrolling on scroll and removes it after idle timeout', async () => {
    const wrapper = mount(Host)
    await nextTick()
    const el = wrapper.get('.ui-scroll').element as HTMLElement

    expect(el.classList.contains('is-scrolling')).toBe(false)

    el.dispatchEvent(new Event('scroll'))
    expect(el.classList.contains('is-scrolling')).toBe(true)

    vi.advanceTimersByTime(499)
    expect(el.classList.contains('is-scrolling')).toBe(true)

    vi.advanceTimersByTime(1)
    expect(el.classList.contains('is-scrolling')).toBe(false)
    wrapper.unmount()
  })

  it('installs global capture auto-hide scroll across scrollable descendants and skips collapsed rail', () => {
    const cleanup = installGlobalAutoHideScroll(600)

    const modalBody = document.createElement('div')
    const collapsedRail = document.createElement('aside')
    collapsedRail.className = 'rail rail--collapsed'
    const collapsedNav = document.createElement('nav')
    collapsedRail.appendChild(collapsedNav)

    document.body.append(modalBody, collapsedRail)

    modalBody.dispatchEvent(new Event('scroll'))
    collapsedNav.dispatchEvent(new Event('scroll'))

    expect(modalBody.classList.contains('is-scrolling')).toBe(true)
    expect(collapsedNav.classList.contains('is-scrolling')).toBe(false)

    vi.advanceTimersByTime(600)
    expect(modalBody.classList.contains('is-scrolling')).toBe(false)

    cleanup()
    modalBody.remove()
    collapsedRail.remove()
  })
})
