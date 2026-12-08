import { computed } from 'vue'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ShellTopbar from '../ShellTopbar.vue'
import ShellRail from '../ShellRail.vue'

const pushMock = vi.fn()
const appStoreState = {
  sidebarCollapsed: true,
  mobileOpen: false,
  sidebarScrollTop: 0,
  siteName: 'ChatGPT',
  siteLogo: '',
  siteVersion: '0.2.26-clawai.1',
  publicSettingsLoaded: true,
  contactInfo: '',
  docUrl: '',
  cachedPublicSettings: {},
  toggleMobileSidebar: vi.fn(),
  toggleSidebar: vi.fn(),
  setMobileOpen: vi.fn(),
}

vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/dashboard', name: 'Dashboard', meta: { title: 'Dashboard' }, params: {} }),
  useRouter: () => ({ push: pushMock }),
}))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})
vi.mock('@/stores', () => ({
  useAppStore: () => appStoreState,
  useAuthStore: () => ({
    user: { username: 'Tester', email: 'test@example.com', role: 'user', balance: 12.5, frozen_balance: 0 },
    isAdmin: false,
    isSimpleMode: false,
    logout: vi.fn(),
  }),
  useOnboardingStore: () => ({ replay: vi.fn() }),
}))
vi.mock('@/stores/app', () => ({
  useAppStore: () => appStoreState,
}))
vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({ customMenuItems: [] }),
}))
vi.mock('../useShellNav', () => ({
  useShellNav: () => ({
    sections: computed(() => [
      {
        key: 'workspace',
        title: 'Workspace',
        items: [
          { path: '/dashboard', label: 'Dashboard' },
          { path: '/keys', label: 'API Keys' },
        ],
      },
    ]),
    homePath: computed(() => '/dashboard'),
    isActive: () => false,
    isGroupActive: () => false,
    isGroupExpanded: () => false,
    handleGroupClick: vi.fn(),
    handleMenuItemClick: vi.fn(),
  }),
}))

describe('Shell UI polish', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  afterEach(() => {
    pushMock.mockReset()
  })

  it('opens the quick jump palette with Ctrl+K and navigates on click', async () => {
    const wrapper = mount(ShellTopbar, {
      global: {
        stubs: {
          RouterLink: { template: '<a><slot /></a>' },
          LocaleSwitcher: true,
          SubscriptionProgressMini: true,
          AnnouncementBell: true,
          Icon: true,
          Teleport: true,
          Transition: true,
        },
      },
    })

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await wrapper.vm.$nextTick()

    const input = wrapper.get<HTMLInputElement>('.cmd-search__input')
    await input.setValue('keys')
    const items = wrapper.findAll('.cmd-item')
    expect(items).toHaveLength(1)
    await items[0].trigger('click')
    expect(pushMock).toHaveBeenCalledWith('/keys')
    wrapper.unmount()
  })

  it('marks collapsed sidebar rail with rail--collapsed class for scrollbar hiding', () => {
    const wrapper = mount(ShellRail, {
      global: {
        stubs: {
          RouterLink: { template: '<a><slot /></a>' },
          VersionBadge: true,
          Icon: true,
          Transition: true,
        },
      },
    })

    expect(wrapper.get('aside.rail').classes()).toContain('rail--collapsed')
    expect(wrapper.get('nav.rail__nav').classes()).toContain('ui-scroll')
    wrapper.unmount()
  })
})
