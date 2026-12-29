import { expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import UpgradeHistory from '../src/components/UpgradeHistory.vue'
import CommunicationTimeline from '../src/components/CommunicationTimeline.vue'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../src/api/client', () => ({ fixtureMode: false, get }))
vi.mock('../src/api/hubExtras', () => ({ hubBase: '/hub' }))
vi.mock('../src/api/forwarding', () => ({ history: async () => ({ rows: [] }) }))
vi.mock('../src/state/workspace', () => ({ bootstrapResource: { data: null }, lineLabel: vi.fn() }))
const options = () => ({ attachTo: document.body, global: { plugins: [createI18n({ legacy: false, locale: 'en' })] } })

it('reveals an older update by exact ID, responds to a second notice, and preserves manual filters across polling', async () => {
  const items = Array.from({ length: 18 }, (_, i) => ({
    id: 'nas:' + i, source: 'native', status: 'success', started: 1700000000000 + i
  }))
  get.mockResolvedValue({ items, persistent: true })
  const view = mount(UpgradeHistory, { ...options(), props: { notice: 'nas:15' } })
  try {
    await flushPromises()
    expect(view.findAll('article')).toHaveLength(16)
    expect(view.get('article[aria-current]').element).toBe(document.activeElement)
    await view.get('.filters button:last-child').trigger('click')
    await view.setProps({ revision: 1 })
    await flushPromises()
    expect(view.find('article').exists()).toBe(false)
    await view.setProps({ notice: 'nas:1' })
    await flushPromises()
    expect(view.findAll('article')[1].element).toBe(document.activeElement)
    await view.setProps({ notice: 'unknown"]' })
    await flushPromises()
    expect(view.find('article[aria-current]').exists()).toBe(false)
    expect(view.get('.notice-missing').text()).toContain('No matching')
  } finally { view.unmount() }
})

it('isolates a journal event from calls with the same millisecond, including late journal data and older entries', async () => {
  const events = Array.from({ length: 24 }, (_, i) => ({ level: 'warning', text: 'event ' + i, at: 2000 - i }))
  get.mockImplementation(async (path: string) => ({ items: path.endsWith('/activity') ? [
    { kind: 'calls', at: 1980, action: 'incoming' }
  ] : [] }))
  const view = mount(CommunicationTimeline, { ...options(), props: { events: [], readAt: 0, notice: 1980 } })
  try {
    await flushPromises()
    expect(view.find('li[aria-current]').exists()).toBe(false)
    await view.setProps({ events })
    await flushPromises()
    expect(view.get('li[aria-current]').text()).toContain('event 20')
    expect(view.get('li[aria-current]').element).toBe(document.activeElement)
    await view.get('button').trigger('click')
    await view.setProps({ notice: 1999 })
    await flushPromises()
    expect(view.get('li[aria-current]').text()).toContain('event 1')
    await view.setProps({ notice: undefined })
    expect(view.find('[aria-current]').exists()).toBe(false)
  } finally { view.unmount() }
})
