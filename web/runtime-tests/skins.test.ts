import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import messages from '../src/i18n/locales/zh-CN'
import { hubLayout, homeGroups } from '../src/state/hubLayout'

const styles = { cards: 'cards.css', night: 'night.css', signal: 'signal.css' }
const root = document.documentElement
const i18n = () => createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })
const fresh = () => import('../src/state/appearance')

vi.mock('../src/components/GatewayOverview.vue', () => ({ default: { template: '<div class="gateway"/>' } }))
vi.mock('../src/components/OrbitalEarth.vue', () => ({ default: { template: '<canvas/>' } }))

beforeEach(() => {
  vi.resetModules()
  localStorage.clear()
  delete root.dataset.skin
  delete root.dataset.theme
})
afterEach(() => { for (const file of Object.values(styles)) vi.doUnmock(`../src/styles/skins/${file}`) })

it('keeps the classic dark interface when nothing was chosen or the saved value is unknown', async () => {
  localStorage.setItem('homesim.skin', 'toString')
  const state = await fresh()
  await state.initializeAppearance()
  expect(state.skin.value).toBe('classic')
  expect(root.dataset.skin).toBeUndefined()
  expect(root.dataset.theme).toBe('dark')
})

it('saves the skin and remembers light or dark for each one separately', async () => {
  localStorage.setItem('homesim.appearance', 'light')
  let state = await fresh()
  await state.initializeAppearance()
  expect(await state.setSkin('night')).toBe(true)
  expect([root.dataset.skin, root.dataset.theme]).toEqual(['night', 'dark'])
  state.toggleAppearance()
  await state.setSkin('signal')
  expect([root.dataset.skin, root.dataset.theme]).toEqual(['signal', 'light'])
  state.toggleAppearance()

  vi.resetModules()
  state = await fresh()
  await state.initializeAppearance()
  expect([root.dataset.skin, root.dataset.theme]).toEqual(['signal', 'dark'])
  await state.setSkin('night')
  expect(root.dataset.theme).toBe('light')
  await state.setSkin('classic')
  expect(root.dataset.skin).toBeUndefined()
  expect(root.dataset.theme).toBe('light')
})

it('stays on the current skin and says so when the new one cannot be downloaded', async () => {
  vi.doMock('../src/styles/skins/cards.css', () => { throw new Error('offline') })
  const state = await fresh()
  await state.initializeAppearance()
  const { default: SkinPicker } = await import('../src/components/SkinPicker.vue')
  const picker = mount(SkinPicker, { global: { plugins: [i18n()] } })
  const options = picker.findAll('button')
  expect(options).toHaveLength(4)
  await options[1]!.trigger('click')
  await vi.waitFor(() => expect(picker.find('[role="alert"]').exists()).toBe(true))
  expect(options[0]!.attributes('aria-pressed')).toBe('true')
  expect(localStorage.getItem('homesim.skin')).toBeNull()
  await options[2]!.trigger('click')
  await vi.waitFor(() => expect(options[2]!.attributes('aria-pressed')).toBe('true'))
  expect(picker.find('[role="alert"]').exists()).toBe(false)
  picker.unmount()
})

it('lets the last of two quick choices win', async () => {
  const state = await fresh()
  await state.initializeAppearance()
  await Promise.all([state.setSkin('cards'), state.setSkin('signal')])
  expect(root.dataset.skin).toBe('signal')
  expect(localStorage.getItem('homesim.skin')).toBe('signal')
})

const now = new Date().toISOString()
const thread = (key: string, line: string, content: string) => ({
  key, line_id: line, peer: '10690000', last_content: content, last_timestamp: now, last_direction: 'incoming', unread_count: 1, message_count: 1
})
async function home(skin: string, errors: string[] = []) {
  const { default: SkinHome } = await import('../src/components/SkinHome.vue')
  const threads = [thread('a', 'line-a', '【示例】验证码 135790，五分钟内有效。'), thread('b', 'line-b', '晚上一起吃饭')]
  const line = (id: string, registered: boolean) => ({
    line: { id, line_id: id, iccid: '', carrier: id, phone_number: '' }, number: '', ip: '', usb: false,
    label: id, registered, bars: registered ? 4 : null, strength: registered ? '80%' : null, alert: ''
  })
  return mount(SkinHome, {
    props: {
      skin, errors, threads, lines: [line('line-a', true), line('line-b', false)],
      activities: threads.map(item => ({ kind: 'message', key: item.key, timestamp: now, thread: item })),
      figures: { unread: null, missed: 0, online: 1, present: 2, callReady: null, messageReady: null, month: '—', today: '—' },
      loading: false, lineNotice: '', messageUnavailable: '', dialUnavailable: ''
    } as never,
    global: { plugins: [i18n()], stubs: { RouterLink: { template: '<a><slot/></a>' } } }
  })
}

it.each(['cards', 'night', 'signal'])('%s home shows the newest code, unknown figures and load errors', async skin => {
  const view = await home(skin, ['短信加载失败'])
  await flushPromises()
  expect(view.text()).toContain('135790')
  expect(view.get('[role="status"]').text()).toBe('短信加载失败')
  // An unknown count must not read as zero.
  expect(view.get('.skin-stats').text()).toContain('—')
  view.unmount()
})

it('shows consistent levels while retaining the native metric and a single voice status', async () => {
  const { homeSignalBars } = await import('../src/state/moduleContacts')
  const { homeVoice } = await import('../src/i18n/fleetVitals')
  const { readModuleRoutes } = await import('../src/state/moduleContacts')
  const v = readModuleRoutes({devices: [{id: 'a', line_epoch: 1, online: true, registered: true,
    diagnostics: {voice: 'no_imsa', rsrp: -100}}]}).get('a')!.vitals
  expect(homeSignalBars(null, -100)).toBe(3)
  expect(homeSignalBars(67)).toBe(3)
  expect(homeSignalBars(0, -90)).toBe(0)
  expect(homeSignalBars(101, -200)).toBeNull()
  expect(homeVoice(v, 'zh-CN')).toBe('IMS 待确认')
  expect(homeVoice({...v, active: false}, 'zh-CN')).toBe('已离线')
  const view = await home('cards')
  const lines = ['-100 dBm', '67%'].map((strength, i) => ({
    line: {id: String(i), iccid: 'rsh:test:1', phone_number: ''}, number: '', registered: true,
    strength, bars: 3, vitals: v, voice: homeVoice(v, 'zh-CN')
  }))
  await view.setProps({ lines } as never)
  const facts = view.findAll('.skin-sim__facts')
  expect(facts[0]!.text()).toBe(facts[1]!.text())
  expect(facts[0]!.text().match(/IMS/g)).toHaveLength(1)
  expect(facts.map(row => row.get('.home-signal').attributes('title'))).toEqual(['RSRP -100 dBm', '67%'])
  view.unmount()
})

it('narrows the page to one SIM card and back', async () => {
  const view = await home('cards')
  const faces = view.findAll('.skin-sim__face')
  await faces[1]!.trigger('click')
  expect(faces[1]!.attributes('aria-pressed')).toBe('true')
  expect(view.findAll('.skin-item')).toHaveLength(1)
  expect(view.text()).not.toContain('135790')
  await faces[1]!.trigger('click')
  expect(view.findAll('.skin-item')).toHaveLength(2)
  view.unmount()
})

it('clears the card filter when the owner switches to a different skin', async () => {
  const view = await home('cards')
  await view.findAll('.skin-sim__face')[1]!.trigger('click')
  expect(view.text()).not.toContain('135790')
  await view.setProps({ skin: 'signal' } as never)
  expect(view.get('.skin-hero__digits').text()).toContain('135790')
  await view.setProps({ skin: 'cards' } as never)
  expect(view.findAll('.skin-item')).toHaveLength(2)
  view.unmount()
})

it('expires the large code while the page stays open', async () => {
  vi.useFakeTimers()
  try {
    const view = await home('signal')
    expect(view.find('.skin-hero__digits').exists()).toBe(true)
    vi.setSystemTime(Date.parse(now) + 86_400_100)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(view.find('.skin-hero__digits').exists()).toBe(false)
    expect(view.text()).not.toContain('短信都看完了')
    view.unmount()
  } finally { vi.useRealTimers() }
})

it('honours blocks the owner hid', async () => {
  const saved = hubLayout.tiles.map(tile => ({ ...tile }))
  try {
    const { hubLayout: live } = await import('../src/state/hubLayout')
    live.tiles = homeGroups.map(id => ({ id, visible: id === 'metrics', expanded: false }))
    const view = await home('signal')
    expect(view.find('.gateway').exists()).toBe(true)
    expect(view.find('.skin-stats').exists()).toBe(false)
    expect(view.text()).not.toContain('135790')
    view.unmount()
  } finally { hubLayout.tiles = saved }
})
