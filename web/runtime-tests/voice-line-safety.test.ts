import { afterEach, beforeEach, expect, it, vi } from 'vitest'
vi.mock('../src/api/client', async original => ({
  ...await original<typeof import('../src/api/client')>(),
  writeJSON: vi.fn(async (path: string) => {
    if (path !== '/api/v1/dial-rules') throw new Error('Unexpected request')
    return { contacts: {}, prefixes: [], revision: 0 }
  })
}))
import { enableAutoUnmount, flushPromises, mount, shallowMount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { parseBootstrap } from '../src/api/normalize'
import { writeJSON } from '../src/api/client'
import type { CallRecord, LineSummary } from '../src/api/types'
import DialerPanel from '../src/components/DialerPanel.vue'
import LineSelector from '../src/components/LineSelector.vue'
import ContactSuggestInput from '../src/components/ContactSuggestInput.vue'
import CallsView from '../src/views/CallsView.vue'
import RecordingsView from '../src/views/RecordingsView.vue'
import messages from '../src/i18n/locales/zh-CN'
import { callState, dial } from '../src/state/call'
import { lineNeedsConfirmation, lineSelectionState, selectLine } from '../src/state/lineSelection'
import { recordingCatalogState } from '../src/state/recording'
import { loadRedialNumber, rememberDialedNumber, resetRedial } from '../src/state/redial'
import { closeDialer, openDialer, openDialerAndCall, resetUIState, uiState } from '../src/state/ui'
import { bootstrapResource, callsResource, contactsResource } from '../src/state/workspace'

// Exercise the actual selector, Enter key, request watcher and line resolution.
// Stub the outgoing command and data loaders so a test can never place a call.
vi.mock('../src/state/call', async original => ({
  ...await original<typeof import('../src/state/call')>(),
  dial: vi.fn()
}))
vi.mock('../src/state/workspace', async original => ({
  ...await original<typeof import('../src/state/workspace')>(),
  loadContacts: vi.fn(), loadBootstrap: vi.fn(), refreshCalls: vi.fn(), refreshContacts: vi.fn()
}))
vi.mock('../src/state/recording', async original => ({
  ...await original<typeof import('../src/state/recording')>(),
  resetDialerRecording: vi.fn(), refreshRecordingEntries: vi.fn(), refreshRecordingWorkspace: vi.fn()
}))
vi.mock('../src/state/redial', async original => ({
  ...await original<typeof import('../src/state/redial')>(), loadRedialNumber: vi.fn()
}))
vi.mock('../src/state/session', () => ({
  sessionState: { status: 'authenticated', role: 'member', userID: 'test', allowedLineIDs: ['host', 'stick', 'gone'] }
}))
vi.mock('vue-router', async original => ({
  ...await original<typeof import('vue-router')>(),
  useRoute: () => ({ query: { selected: 'record' } }),
  useRouter: () => ({})
}))

const target = '+12025550123'
const host = { id: 'host', iccid: 'fixture-host' }
const stick = { id: 'stick', iccid: 'fixture-stick', imsi: 'fixture-subscription' }
function serve(lines: Partial<LineSummary>[], catalog = lines, defaultLine = 'host') {
  const line = (item: Partial<LineSummary>) => ({
    device_imei: 'device-' + item.id, state: 'registered',
    radio_desired_enabled_known: true, radio_desired_enabled: true,
    capabilities: { dial: true, media: true }, ...item
  })
  bootstrapResource.data = parseBootstrap({
    capabilities: {
      agent_connected: true, dial: true, webrtc_audio: true, message: true,
      device_control: false, volte_control: false, vowifi_control: false
    },
    lines: lines.map(line), line_catalog: catalog.map(line),
    line_settings: { revision: 1, default_line_id: defaultLine },
    system_settings: { revision: 1, language: 'auto' }
  })
  bootstrapResource.status = 'ready'
}

const plugins = () => [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })]
const show = () => mount(DialerPanel, {
  props: { permanent: true }, global: { plugins: plugins(), stubs: { CallSurface: true, LineSuggestion: true } }
})
type Panel = ReturnType<typeof show>
const selected = (view: Panel) => view.getComponent(LineSelector).props('modelValue')
const blocked = (view: Panel) => view.get<HTMLButtonElement>('.call-button').element.disabled
const input = (view: Panel) => view.get<HTMLInputElement>('input[type="tel"]')
async function choose(view: Panel, index: number) {
  await vi.dynamicImportSettled()
  await view.get('.line-selector__control').trigger('click')
  await view.get('[data-option-index="' + index + '"]').trigger('click')
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  resetUIState()
  resetRedial()
  bootstrapResource.data = null
  contactsResource.data = []
  callState.reservations = []
  vi.mocked(dial).mockReset().mockResolvedValue(false)
  vi.mocked(loadRedialNumber).mockClear()
})

it('selects the longest matching rule and blocks a conflicting contact until confirmed', async () => {
  serve([host, stick])
  vi.mocked(writeJSON).mockResolvedValueOnce({ contacts:{}, revision:1, prefixes:[
    {prefix:'+1',line_id:'host'}, {prefix:'+1202',line_id:'stick'}
  ] })
  const view = show()
  await input(view).setValue(target)
  await vi.dynamicImportSettled()
  expect(selected(view)).toBe('stick')
  expect(blocked(view)).toBe(false)
  openDialer(target, 'Test', 'host', 'contact')
  await vi.dynamicImportSettled()
  expect(selected(view)).toBe('host')
  expect(blocked(view)).toBe(true)
  await input(view).trigger('keydown', {key:'Enter'})
  expect(dial).not.toHaveBeenCalled()
  await view.get('.route-choice button').trigger('click')
  await view.get('.call-button').trigger('click')
  expect(dial).toHaveBeenCalledExactlyOnceWith(target,'host',undefined)
})

it('uses only the original voice line even when a contact and the top bar prefer another SIM', async () => {
  serve([host, stick])
  contactsResource.data = [{
    id: 'person', display_name: 'Test', preferred_line_id: 'host', favorite: false,
    phones: [{ id: 'phone', primary: true, number: target, normalized_number: target, label: '', region: 'US' }]
  }]
  const view = show()
  openDialerAndCall(target, 'Test', ' stick ')
  await flushPromises()
  expect(selected(view)).toBe('stick')
  expect(dial).toHaveBeenCalledExactlyOnceWith(target, 'stick', undefined)
  expect(lineSelectionState.selectedLineID).toBe('host')
})

it.each(['gone', '  '])('requests a deliberate selection for missing callback line "%s"', async id => {
  serve([host])
  openDialerAndCall(target, '', id)
  const view = show()
  await flushPromises()
  expect(selected(view)).toBe('')
  expect(input(view).element.value).toBe(target)
  expect(view.text()).toContain('无法确认原线路')
  expect(blocked(view)).toBe(true)
  await input(view).trigger('keydown', { key: 'Enter' })
  serve([host, { id: 'gone', iccid: 'new' }])
  await nextTick()
  expect(blocked(view)).toBe(true)
  expect(dial).not.toHaveBeenCalled()
  await choose(view, 0)
  expect(dial).not.toHaveBeenCalled()
  await view.get('.call-button').trigger('click')
  expect(dial).toHaveBeenCalledExactlyOnceWith(target, 'host', undefined)
})

it('keeps an offline callback on its line and never queues it for reconnection', async () => {
  serve([host], [host, stick])
  const view = show()
  openDialerAndCall(target, '', 'stick')
  await flushPromises()
  expect(blocked(view)).toBe(true)
  expect(selected(view)).toBe('stick')
  expect(view.text()).toContain(messages.lines.deviceOfflineNoSwitch)
  serve([host, stick])
  await flushPromises()
  expect(dial).not.toHaveBeenCalled()
  await input(view).trigger('keydown', { key: 'Enter' })
  expect(dial).toHaveBeenCalledExactlyOnceWith(target, 'stick', undefined)
})

it.each([
  { capabilities: { dial: false, media: true } },
  { capabilities: { dial: true, media: false } },
  { capabilities: {} },
  { state: 'offline' },
  { state: 'searching' },
  { registration_state_known: true, registration_state: 'home-sms-only' },
  { radio_desired_enabled: false },
  { trust_notice: { state: 'OBSERVATION', enforced: true, outgoing_allowed: false, remaining_seconds: 60 } }
])('does not switch a half-typed draft after losing voice readiness %o', async change => {
  serve([host, stick], [host, stick], 'stick')
  const view = show()
  await input(view).setValue(target)
  selectLine('host')
  serve([host, { ...stick, ...change }])
  await nextTick()
  expect(selected(view)).toBe('stick')
  expect(blocked(view)).toBe(true)
  await input(view).trigger('keydown', { key: 'Enter' })
  expect(dial).not.toHaveBeenCalled()
  await choose(view, 0)
  await view.get('.call-button').trigger('click')
  expect(dial).toHaveBeenCalledExactlyOnceWith(target, 'host', undefined)
})

it('keeps a manually chosen line through a contact suggestion, capability loss and recovery', async () => {
  serve([host, stick])
  const view = show()
  await choose(view, 1)
  view.getComponent(ContactSuggestInput).vm.$emit('select', {
    contact: { display_name: 'Other', preferred_line_id: 'host' }, phone: { number: target }
  })
  selectLine('host')
  serve([host, { ...stick, capabilities: { media: false } }])
  await nextTick()
  expect(selected(view)).toBe('stick')
  expect(blocked(view)).toBe(true)
  serve([host, stick])
  await vi.dynamicImportSettled()
  expect(blocked(view)).toBe(true)
  await view.get('.route-choice button').trigger('click')
  await view.get('.call-button').trigger('click')
  expect(dial).toHaveBeenCalledExactlyOnceWith(target, 'stick', undefined)
})

it.each(['iccid', 'imsi'] as const)('requires a fresh choice after a same-ID %s swap in place', async field => {
  serve([host, stick])
  openDialer(target, '', 'stick')
  const view = show()
  bootstrapResource.data!.lines[1]![field] = 'replacement-secret'
  await input(view).trigger('keydown', { key: 'Enter' })
  expect(view.text()).toContain('SIM 卡可能已更换')
  expect(view.html()).not.toContain('replacement-secret')
  expect(selected(view)).toBe('')
  expect(blocked(view)).toBe(true)
  expect(dial).not.toHaveBeenCalled()
  await choose(view, 1)
  expect(blocked(view)).toBe(false)
  await view.get('.call-button').trigger('click')
  expect(dial).toHaveBeenCalledExactlyOnceWith(target, 'stick', undefined)
})

it('detects replacement before the callback, then forgets the warning on sign-out', async () => {
  serve([host, stick])
  serve([host, { ...stick, iccid: 'replacement' }])
  expect(lineNeedsConfirmation('stick')).toBe(true)
  openDialerAndCall(target, '', 'stick')
  const view = show()
  await flushPromises()
  expect(blocked(view)).toBe(true)
  expect(dial).not.toHaveBeenCalled()
  bootstrapResource.data = null
  expect(lineNeedsConfirmation('stick')).toBe(false)
})

it('compares the first live snapshot with the previously offline catalog identity', async () => {
  serve([host], [host, stick])
  serve([host, { ...stick, imsi: 'different-subscription' }])
  openDialerAndCall(target, '', 'stick')
  const view = show()
  await flushPromises()
  expect(blocked(view)).toBe(true)
  expect(dial).not.toHaveBeenCalled()
})

it('asks for a new selection when an unidentified device reconnects before a callback', async () => {
  const device = { id: 'stick' }
  serve([host, device])
  serve([host])
  serve([host, device])
  openDialerAndCall(target, '', 'stick')
  const view = show()
  await flushPromises()
  expect(lineNeedsConfirmation('stick')).toBe(false)
  expect(blocked(view)).toBe(true)
  expect(dial).not.toHaveBeenCalled()
  await choose(view, 1)
  await view.get('.call-button').trigger('click')
  expect(dial).toHaveBeenCalledExactlyOnceWith(target, 'stick', undefined)
})

it('catches a rapid disconnect and reconnect within the same render frame', async () => {
  const device = { id: 'stick' }
  serve([host, device])
  const view = show()
  await choose(view, 1)
  await input(view).setValue(target)
  serve([host])
  serve([host, device])
  await input(view).trigger('keydown', { key: 'Enter' })
  expect(blocked(view)).toBe(true)
  expect(dial).not.toHaveBeenCalled()
})

it('does not erase a new draft when an earlier outgoing request succeeds later', async () => {
  serve([host, stick])
  const pending = Promise.withResolvers<boolean>()
  vi.mocked(dial).mockReturnValueOnce(pending.promise)
  const view = show()
  openDialerAndCall(target, '', 'stick')
  await flushPromises()
  expect(dial).toHaveBeenCalledTimes(1)
  openDialer('+12025550111', '', 'host')
  await nextTick()
  pending.resolve(true)
  await flushPromises()
  expect(input(view).element.value).toBe('+12025550111')
  expect(selected(view)).toBe('host')
})

it('blocks a callback on a reserved line without replaying it when the reservation clears', async () => {
  serve([host, stick])
  callState.reservations = [{ line_id: 'stick', request_id: 'reserved', control_state: 'occupied', created_at: '' }]
  openDialerAndCall(target, '', 'stick')
  const view = show()
  await flushPromises()
  expect(blocked(view)).toBe(true)
  expect(view.text()).toContain(messages.calls.lineInUse)
  callState.reservations = []
  await flushPromises()
  expect(dial).not.toHaveBeenCalled()
  expect(selected(view)).toBe('stick')
})

it('a closed or superseded one-click action never submits a later draft', async () => {
  serve([host, stick])
  openDialerAndCall(target, '', 'stick')
  const view = show()
  closeDialer()
  await flushPromises()
  openDialerAndCall(target, '', 'stick')
  await nextTick()
  openDialer('+12025550111', '', 'host')
  await flushPromises()
  expect(dial).not.toHaveBeenCalled()
  expect(input(view).element.value).toBe('+12025550111')
  expect(selected(view)).toBe('host')
})

it('redial fills a number first and still checks for a SIM change before the second press', async () => {
  serve([host, stick], [host, stick], 'stick')
  rememberDialedNumber('stick', target)
  const view = show()
  await view.get('.call-button').trigger('click')
  expect(input(view).element.value).toBe(target)
  serve([host, { ...stick, iccid: '' }])
  await nextTick()
  await input(view).trigger('keydown', { key: 'Enter' })
  expect(blocked(view)).toBe(true)
  expect(dial).not.toHaveBeenCalled()
})

it('hides cached redial data and avoids a history read on a reassigned or missing SIM', async () => {
  serve([host, stick])
  rememberDialedNumber('stick', target)
  serve([host, { ...stick, iccid: 'new-card' }], [host, stick], 'stick')
  const view = show()
  await flushPromises()
  expect(view.html()).not.toContain(target)
  expect(blocked(view)).toBe(true)
  openDialer('+12025550111', '', 'gone')
  await flushPromises()
  expect(loadRedialNumber).not.toHaveBeenCalled()
  expect(dial).not.toHaveBeenCalled()
})

it('loads redial for the chosen SIM only when the number field is empty', async () => {
  serve([host, stick])
  openDialer(target, '', 'stick')
  const view = show()
  await flushPromises()
  expect(loadRedialNumber).not.toHaveBeenCalled()
  await input(view).setValue('')
  expect(loadRedialNumber).toHaveBeenCalledExactlyOnceWith('stick')
})

function history(kind: 'calls' | 'recordings', lineID: string, remoteNumber = target) {
  const call: CallRecord = {
    id: 'record', line_id: lineID, direction: 'incoming', remote_number: remoteNumber,
    started_at: '2026-02-10T01:02:03Z', duration_seconds: 5, missed: false, read: true, favorite: false
  }
  callsResource.status = 'ready'
  callsResource.data = [call]
  recordingCatalogState.query = ''
  recordingCatalogState.status = 'ready'
  recordingCatalogState.data = [{
    id: 'record', call_id: call.id, call, segment_index: 1, status: 'ready',
    recorded_at: call.started_at, duration_seconds: 5, size_bytes: 8000, playable: true, favorite: false
  }]
  return shallowMount(kind === 'calls' ? CallsView : RecordingsView, {
    global: {
      plugins: plugins(),
      stubs: {
        WorkspaceMasterDetail: { template: '<div><slot name="detail" /></div>' },
        WorkspaceDetailPane: { template: '<div><slot /></div>' },
        WorkspaceDetailHeader: { template: '<div><slot name="actions" /></div>' },
        WorkspaceDetailActions: { template: '<div><slot name="primary" /></div>' },
        RouterLink: true
      }
    }
  })
}

for (const page of ['calls', 'recordings'] as const) {
  it(page + ' passes the exact SIM through the callback button and dials just once', async () => {
    serve([host, stick])
    const view = show()
    const detail = history(page, 'stick')
    await detail.get('.workspace-detail-command--primary').trigger('click')
    await flushPromises()
    expect(selected(view)).toBe('stick')
    expect(dial).toHaveBeenCalledExactlyOnceWith(target, 'stick', undefined)
  })

  it(page + ' keeps a removed SIM in the request without dialing the default', async () => {
    serve([host])
    const view = show()
    const detail = history(page, 'gone')
    await detail.get('.workspace-detail-command--primary').trigger('click')
    await flushPromises()
    expect(uiState.dialLineKey).toBe('gone')
    expect(blocked(view)).toBe(true)
    expect(input(view).element.value).toBe(target)
    expect(dial).not.toHaveBeenCalled()
  })

  it(page + ' offers no callback for a withheld caller ID', async () => {
    serve([host, stick])
    const detail = history(page, 'stick', '')
    await flushPromises()
    expect(detail.find('.workspace-detail-command--primary').exists()).toBe(false)
    expect(dial).not.toHaveBeenCalled()
  })
}
