import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it, vi } from 'vitest'
import SmsLibrary from '../src/components/SmsLibrary.vue'
import { brandIndex } from '../src/utils/smsInsight'
import { dayBoundary } from '../src/utils/smsLibrary'

const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('../src/api/smsLibrary', () => ({ messageLibrary: request }))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: vi.fn() }))
vi.mock('../src/state/session', () => ({
  sessionState: { userID: 'viewer', status: 'authenticated', role: 'member', allowedLineIDs: ['red'] }
}))
const row = {
  id: '51', peer: '106001', line_id: 'red', timestamp: '2026-01-03T10:00:00Z',
  content: '【建行】账单', direction: 'incoming', details: { platform: '建行', topics: ['bill'] }
}
function mountInbox(initial: 'all' | 'vault') {
  return mount(SmsLibrary, {
    props: { brands: brandIndex([]), brandProblem: false, paused: false, line: 'red', lines: [], initial },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN' })],
      stubs: {
        OverlayDialog: { props: ['open'], template: '<div v-if="open"><slot /></div>' },
        SelectControl: true
      }
    }
  })
}
const page = { rows: [row], rules: { auto_clean: false }, now: row.timestamp, scanned: 1 }
it('preserves combined search when opening and returning from the original message, then edits a brand', async () => {
  request.mockReset().mockResolvedValue(page)
  const panel=mountInbox('all')
  const button=(name:string) => panel.findAll('button').find(el=>el.text()===name)!
  try {
    await flushPromises()
    await panel.get('.sl-entry .secondary-button').trigger('click')
    await panel.get('input[placeholder]').setValue('账单')
    const fields=panel.findAll('.sl-grid input')
    await fields[0]!.setValue('106')
    await fields[1]!.setValue('海岸')
    await fields[2]!.setValue('2026-01-02')
    await fields[3]!.setValue('2026-01-04')
    await panel.get('.sl-search').trigger('submit')
    await flushPromises()
    expect(request.mock.lastCall![0].query).toMatchObject({
      contact:'海岸',sender:'106',line_id:'red',keyword:'账单',
      since:dayBoundary('2026-01-02'),before:dayBoundary('2026-01-04',true)
    })
    await panel.get('article button').trigger('click')
    expect(panel.emitted('open')?.[0]?.[0]).toEqual(row)
    await panel.setProps({paused:true})
    expect(panel.find('.sl-search').exists()).toBe(false)
    await panel.setProps({paused:false})
    expect((panel.findAll('.sl-grid input')[1]!.element as HTMLInputElement).value).toBe('海岸')
    expect(request).toHaveBeenCalledTimes(2)
    await button('归组纠错').trigger('click')
    await panel.get('.sl-brand-editor input').setValue('海岸')
    const brands=[{line_id:'red',peer:'106001',source:'建行',label:'海岸'}]
    request.mockResolvedValueOnce({brands})
    await panel.get('.sl-brand-editor').trigger('submit')
    await flushPromises()
    expect(request.mock.lastCall![0]).toEqual({action:'brand',correction:{id:'51',mode:'set',label:'海岸'}})
    expect(panel.emitted('groups')?.[0]?.[0]).toEqual(brands)
    await panel.setProps({brands:brandIndex(brands)})
    expect(panel.get('.sl-group h3').text()).toContain('海岸')
    expect(panel.text()).toContain('106001')
    expect(panel.text()).toContain(row.content)
  } finally {panel.unmount()}
})
it('shows only issuer-provided countdowns, with expired codes collapsed by default', async () => {
  const expires='2026-01-03T10:05:00Z'
  request.mockReset().mockResolvedValue({...page,rows:[
    {...row,expires,details:{code:'000001',topics:['code']}},
    {...row,id:'52',expires,details:{code:'000002',topics:['code'],explicit_lifetime:true}},
    {...row,id:'53',expires:row.timestamp,details:{topics:['code'],explicit_lifetime:true}}
  ]})
  const panel=mountInbox('vault')
  try {
    await flushPromises()
    expect(panel.findAll('.sl-code')).toHaveLength(2)
    expect(panel.get('.sl-code small').text()).toBe('时限未注明')
    expect(panel.findAll('.sl-code small')[1]!.text()).toMatch(/^\d+:\d\d$/)
    await panel.findAll('button').find(b=>b.text().includes('已过期或隐藏'))!.trigger('click')
    expect(panel.findAll('.sl-code')).toHaveLength(3)
    expect(panel.findAll('.sl-code code')).toHaveLength(2)
  } finally {panel.unmount()}
})
