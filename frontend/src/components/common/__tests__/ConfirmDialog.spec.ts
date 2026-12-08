import { nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ConfirmDialog from '../ConfirmDialog.vue'

const messages: Record<string, string> = {
  'common.confirm': 'Confirm',
  'common.cancel': 'Cancel',
  'common.holdToConfirm': 'Hold to confirm',
  'common.holdingToConfirm': 'Keep holding...',
}

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => messages[key] ?? key,
  }),
}))

describe('ConfirmDialog', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('confirms on single click when holdToConfirm is false', async () => {
    const wrapper = mount(ConfirmDialog, {
      props: {
        show: true,
        title: 'Reset Quota',
        message: 'Confirm reset?',
      },
      global: {
        stubs: {
          Teleport: true,
          Icon: true,
        },
      },
    })

    await wrapper.get('.btn-primary').trigger('click')
    expect(wrapper.emitted('confirm')).toHaveLength(1)
    wrapper.unmount()
  })

  it('requires holding until completion and cancels on early release when holdToConfirm is true', async () => {
    const wrapper = mount(ConfirmDialog, {
      props: {
        show: true,
        title: 'Delete Key',
        message: 'Irreversible',
        danger: true,
        holdToConfirm: true,
        holdDurationMs: 500,
      },
      global: {
        stubs: {
          Teleport: true,
          Icon: true,
        },
      },
    })

    const holdBtn = wrapper.get('.confirm-hold-btn')

    // Plain click does not confirm
    await holdBtn.trigger('click')
    expect(wrapper.emitted('confirm')).toBeUndefined()

    // Early release resets progress without confirming
    await holdBtn.trigger('pointerdown', { button: 0 })
    vi.advanceTimersByTime(250)
    await holdBtn.trigger('pointerup')
    vi.advanceTimersByTime(500)
    expect(wrapper.emitted('confirm')).toBeUndefined()
    expect(holdBtn.attributes('data-holding')).toBe('false')

    // Holding for full duration emits confirm once
    await holdBtn.trigger('pointerdown', { button: 0 })
    expect(holdBtn.attributes('data-holding')).toBe('true')
    vi.advanceTimersByTime(550)
    await nextTick()
    expect(wrapper.emitted('confirm')).toHaveLength(1)
    expect(holdBtn.attributes('data-holding')).toBe('false')

    wrapper.unmount()
  })
})
