import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createFixtureGateway } from '../src/api/fixture'
import { ApiError } from '../src/api/types'
import { gateway } from '../src/api/client'
import DiagnosticReport from '../src/components/DiagnosticReport.vue'
import { collectDiagnosticReport } from '../src/state/diagnosticReport'

vi.mock('../src/api/client', () => ({ gateway: {
  getDiagnostics: vi.fn(), listDiagnosticLogs: vi.fn(), downloadDiagnosticLogs: vi.fn()
} }))

const secret = 'PRIVATE 15500001234 fd00::1234 192.0.2.31 token=secret 短信内容 466829'

beforeEach(async () => {
  const fixture = createFixtureGateway()
  const snapshot = await fixture.getDiagnostics()
  const page = await fixture.listDiagnosticLogs()
  snapshot.status = 'degraded'
  snapshot.observed_at = secret
  snapshot.database = { available: false, error: secret }
  snapshot.host_agent.last_error = secret
  Object.assign(snapshot.lines[0]!, {
    id: secret, endpoint_id: secret, iccid: secret, imsi: secret, phone_number: secret,
    line_label: secret, home_operator_name: secret, device_imei: secret, ports: [{ name: secret }],
    failure_reason_code: 15500001234, failure_reason: secret, state: 'failed',
    registration_state_known: true, registration_state: secret, signal_quality: 0,
    radio_desired_enabled_known: true, radio_desired_enabled: secret, capabilities: { media: secret }
  })
  snapshot.active_calls = [{
    id: secret, line_id: secret, phase: 'active', direction: secret, bearer: secret, media_available: false
  }]
  page.entries = ['calls', secret, '__proto__', 'calls'].map((component, i) => ({
    id: 15500001234, timestamp: secret, component, source: secret, caller: secret,
    message: secret, fields: { [secret]: { body: secret } }, level: i === 0 ? 'warn' : 'error'
  }))
  vi.mocked(gateway.getDiagnostics).mockResolvedValue(snapshot)
  vi.mocked(gateway.listDiagnosticLogs).mockResolvedValue(page)
})

afterEach(() => { vi.clearAllMocks() })

it('projects only explicit enum values and booleans, links calls via report-local positions', async () => {
  const report = await collectDiagnosticReport(gateway)
  expect(report?.runtime?.lines[0]).toEqual({
    slot: 1, state: 'failed', has_failure: true, registration: 'unknown', signal: 'weak',
    radio_requested: null, media: null, dial: null, messages: null, emergency_only: false
  })
  expect(report?.runtime?.calls).toEqual([{ slot: 1, phase: 'active', bearer: 'unknown', media: false }])
  expect(report?.logs?.by_component).toEqual({ calls: { warn: 1, error: 1 }, unknown: { warn: 0, error: 2 } })
  expect(JSON.stringify(report)).not.toMatch(/PRIVATE|15500001234|fd00|192\.0\.2|token|secret|短信|466829|fixture|__proto__|2026-/)
})

it('caps oversized samples, reports truncation and omits server errors and stale data', async () => {
  const page = await gateway.listDiagnosticLogs()
  page.entries = [page.entries[0]!, ...Array(500).fill(page.entries[1])]
  vi.mocked(gateway.getDiagnostics).mockRejectedValueOnce(new Error(secret))
  const report = await collectDiagnosticReport(gateway)
  expect(report).toEqual({ format: 'NasSimHub.support.v1', runtime: null, logs: {
    sampled: 500, truncated: true, by_component: { unknown: { warn: 0, error: 500 } }
  } })
  vi.mocked(gateway.listDiagnosticLogs).mockRejectedValueOnce(new ApiError(secret, 503))
  expect((await collectDiagnosticReport(gateway))?.logs).toBeNull()
})

it('never downloads when authorization expires or both sources fail', async () => {
  for (const status of [401, 403]) {
    vi.mocked(gateway.listDiagnosticLogs).mockRejectedValueOnce(new ApiError(secret, status))
    expect(await collectDiagnosticReport(gateway)).toBeNull()
  }
  vi.mocked(gateway.getDiagnostics).mockRejectedValueOnce(new Error(secret))
  vi.mocked(gateway.listDiagnosticLogs).mockRejectedValueOnce(new Error(secret))
  expect(await collectDiagnosticReport(gateway)).toBeNull()
})

function render(locale: string) {
  return mount(DiagnosticReport, { global: { plugins: [createI18n({ legacy: false, locale })] } })
}

it('downloads a local JSON blob on a single click and never invokes the detailed log export', async () => {
  const url = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:report')
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
  const panel = render('zh-CN')
  expect(panel.get('button').text()).toBe('导出脱敏诊断')
  expect(gateway.getDiagnostics).not.toHaveBeenCalled()
  await panel.get('button').trigger('click')
  await flushPromises()
  expect(gateway.listDiagnosticLogs).toHaveBeenCalledWith({ limit: 500 })
  expect(gateway.downloadDiagnosticLogs).not.toHaveBeenCalled()
  expect(click).toHaveBeenCalledTimes(1)
  expect((click.mock.contexts[0] as HTMLAnchorElement).download).toBe('nassimhub-diagnostics.json')
  const file = url.mock.calls[0]![0] as Blob
  expect(file.type).toBe('application/json')
  expect(await file.text()).not.toMatch(/PRIVATE|fixture|15500001234|token|secret/)
  expect(panel.get('[role=status]').text()).toContain('已请求下载')
  panel.unmount()
})

it('only downloads the exact anonymous snapshot shown in preview', async () => {
  const url = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:report')
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
  const panel = render('zh-CN')
  await panel.findAll('button')[1]!.trigger('click')
  await flushPromises()
  const text = panel.get('pre').element.textContent
  expect(text).not.toMatch(/PRIVATE|fixture|15500001234|token|secret/)
  expect(url).not.toHaveBeenCalled()
  await panel.get('button').trigger('click')
  expect(await (url.mock.calls[0]![0] as Blob).text()).toBe(text)
  expect(gateway.getDiagnostics).toHaveBeenCalledTimes(1)
  await panel.findAll('button')[1]!.trigger('click')
  expect(panel.find('pre').exists()).toBe(false)
  panel.unmount()
})

it('does not expose failure details or trigger a late download after leaving the page', async () => {
  const url = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:report')
  const panel = render('en-US')
  vi.mocked(gateway.getDiagnostics).mockRejectedValueOnce(new ApiError(secret, 403))
  await panel.get('button').trigger('click')
  await flushPromises()
  expect(panel.text()).toContain('Export failed')
  expect(panel.text()).not.toContain('PRIVATE')
  const request = panel.get('button').trigger('click')
  panel.unmount()
  await request
  await flushPromises()
  expect(url).not.toHaveBeenCalled()
})
