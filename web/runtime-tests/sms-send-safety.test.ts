import { afterEach, beforeEach, expect, it, vi } from 'vitest'
const prefixes = vi.hoisted(() => [] as Array<{prefix:string;line_id:string}>)
vi.mock('../src/api/client', async original => ({
  ...await original<typeof import('../src/api/client')>(),
  writeJSON: vi.fn(async (path: string) => {
    if (path === '/api/v1/messages/library') return { brands:[] }
    if (path !== '/api/v1/dial-rules') throw new Error('Unexpected request')
    return { contacts: {}, prefixes: [...prefixes], revision: 0 }
  })
}))
import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { nextTick, reactive } from 'vue'
import { gateway } from '../src/api/client'
import { parseMessage } from '../src/api/normalize'
import { ApiError, type BootstrapResponse, type Message, type MessageThread } from '../src/api/types'
import messages from '../src/i18n/locales/zh-CN'
import { messageThreadKeyFromReference, messageThreadReference } from '../src/router/messageRoute'
import { requestConfirmation } from '../src/state/confirmation'
import { selectLine } from '../src/state/lineSelection'
import { sessionState } from '../src/state/session'
import { openDialer } from '../src/state/ui'
import { bootstrapResource, sendMessage, threadsResource } from '../src/state/workspace'
import MessagesView from '../src/views/MessagesView.vue'
import SmsSendReview from '../src/views/messages/SmsSendReview.vue'
import { sessionReplies, smsDispatches } from '../src/views/messages/sessionDrafts'
import { latestMatchingSMS, smsEnvelope, validSMSRecipient } from '../src/views/messages/smsDispatch'

const route = reactive({ name: 'messages', query: {} as Record<string, string>, params: { threadRef: '' } })
const replace = vi.fn()
vi.mock('vue-router', async original => ({
  ...await original<typeof import('vue-router')>(),
  useRoute: () => route, useRouter: () => ({ push: vi.fn(), replace })
}))
vi.mock('../src/state/session', async () => ({
  sessionState: (await import('vue')).reactive({ role: 'member', userID: 'test', status: 'authenticated', allowedLineIDs: ['A','B'] })
}))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: vi.fn() }))
vi.mock('../src/state/ui', async original => ({
  ...await original<typeof import('../src/state/ui')>(), openDialer: vi.fn()
}))
vi.mock('../src/state/feedback', () => ({ showError: vi.fn(), showSuccess: vi.fn() }))
vi.mock('../src/state/workspace', async original => ({
  ...await original<typeof import('../src/state/workspace')>(),
  refreshContacts: vi.fn(), refreshMessageWorkspace: vi.fn(), loadBootstrap: vi.fn(), loadContacts: vi.fn(),
  loadThreads: vi.fn(), loadMessages: vi.fn(), sendMessage: vi.fn(), capabilityReason: () => ''
}))

const number = '+12025550123'
const other = '+12025550124'
const message = { id: '1', direction: 'outgoing', line_id: 'A', peer: number, content: 'hello',
  delivery_status: 'submitted', timestamp: '2026-12-28T12:30:00Z' } as Message
const threads = ['A','B'].map(line => ({
  key: line + '|' + number, line_id: line, peer: number, unread_count: 0,
  last_timestamp: message.timestamp, last_content: '', favorite: false
})) as MessageThread[]
const send = vi.mocked(sendMessage)
const confirm = vi.mocked(requestConfirmation)
const recipient = '.test-number'
const sim = '.test-sim'
const sendButton = '.send-button'
const schedule = '.composer-row .schedule-control'
const text = 'textarea'
const review = '.sms-send-review'

async function show(props: Record<string, unknown> = {}, renderRows = false) {
  const view = shallowMount(MessagesView, {
    props,
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })],
      stubs: {
        RouterLink: true,
        ...(renderRows ? { LoadingSkeletonBoundary: { template: '<div><slot/></div>' } } : {}),
        WorkspaceMasterDetail: { template: '<div><slot name="detail"/></div>' },
        WorkspaceDetailPane: { template: '<div><slot/></div>' },
        WorkspaceDetailHeader: { template: '<div><slot name="identity"/><slot name="actions"/></div>' },
        WorkspaceDetailActions: { template: '<div class="test-actions"><slot name="primary"/></div>' },
        ContactSuggestInput: { props: ['modelValue'], template: '<input class="test-number" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)">' },
        LineSelector: { props: ['modelValue'], template: '<input class="test-sim" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value); $emit(\'change\')">' },
        SmsSendReview
      }
    }
  })
  await flushPromises()
  return view
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  prefixes.length = 0
  replace.mockClear()
  send.mockReset().mockResolvedValue({message})
  confirm.mockReset().mockResolvedValue(true)
  vi.spyOn(gateway, 'listMessages').mockResolvedValue({ items: [message], meta: { limit: 10, next_cursor: '', has_more: false } })
  Object.assign(sessionState, { userID: 'test', allowedLineIDs: ['A','B'] })
  sessionReplies.clear()
  smsDispatches.clear()
  route.query = { compose: '' }
  route.params.threadRef = ''
  bootstrapResource.data = null
  bootstrapResource.data = {
    lines: ['A','B'].map(id => ({ id, iccid: 'sim-' + id, imsi: 'subscriber-' + id, device_imei: '', home_country_iso: 'US', capabilities: { message: true } })),
    line_catalog: [], line_settings: { default_line_id: 'A' }
  } as BootstrapResponse
  threadsResource.status = 'ready'
  threadsResource.data = threads
})

it('routes a new message through its matched SIM, never the global fallback', async () => {
  prefixes.push({prefix:'+1202',line_id:'B'})
  const view = await show()
  await view.get(recipient).setValue(number)
  expect(view.get<HTMLInputElement>(sim).element.value).toBe('B')
  await view.get(text).setValue('hello')
  await view.get(sendButton).trigger('click')
  expect(send).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({to:number,line_id:'B'}))
})

it.each([['recipient', recipient, other], ['SIM', sim, 'B']])('protects a same-text draft after changing its %s, including on remount', async (_, field, value) => {
  const pending = Promise.withResolvers<{message: Message; thread?: MessageThread}>()
  send.mockReturnValueOnce(pending.promise)
  const view = await show()
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  await view.get(sendButton).trigger('click')
  await view.get(field).setValue(value)
  pending.resolve({ message, thread: threads[0] })
  await flushPromises()
  expect(send).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ to: number, line_id: 'A', thread_key: threads[0]!.key }))
  expect(replace).not.toHaveBeenCalled()
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('hello')
  view.unmount()
  const reopened = await show()
  expect(reopened.get<HTMLInputElement>(field).element.value).toBe(value)
  expect(reopened.get<HTMLTextAreaElement>(text).element.value).toBe('hello')
})

it('keeps the original request across timeout, remount, formatted number and conflict, and checks by GET only', async () => {
  send.mockRejectedValueOnce(new ApiError('timeout', 0, 'request_timeout'))
    .mockRejectedValueOnce(new ApiError('in progress', 409, 'conflict'))
  const view = await show()
  await view.get(recipient).setValue('202-555-0123')
  await view.get(text).setValue(' hello ')
  await view.get(sendButton).trigger('click')
  await flushPromises()
  expect(view.get(review).text()).toContain('不会自动重发')
  expect(view.get(schedule).attributes('disabled')).toBeDefined()
  await view.get(text).trigger('keydown', { key: 'Enter' })
  expect(send).toHaveBeenCalledTimes(1)
  view.unmount()
  const again = await show()
  await again.get(recipient).setValue(number)
  expect(again.get(sendButton).attributes('disabled')).toBeDefined()
  await again.get(review + ' button').trigger('click')
  await flushPromises()
  expect(gateway.listMessages).toHaveBeenCalledExactlyOnceWith({ line_id: 'A', peer: number })
  expect(again.get(review).text()).toContain('不一定是本次')
  expect(send).toHaveBeenCalledTimes(1)
  for (const count of [2,3]) {
    await again.get(review + ' button:nth-child(2)').trigger('click')
    await flushPromises()
    expect(send).toHaveBeenCalledTimes(count)
    expect(send.mock.calls[count-1]![0].request_id).toBe(send.mock.calls[0]![0].request_id)
  }
  expect(send.mock.calls[0]![0].request_id).toMatch(/^[a-f0-9]{32}$/)
  expect(again.get<HTMLTextAreaElement>(text).element.value).toBe('')
  expect(again.find(review).exists()).toBe(false)
})

it('blocks a second POST from the dashboard while a matching standalone send is in flight', async () => {
  const pending = Promise.withResolvers<{message: Message}>()
  send.mockReturnValueOnce(pending.promise)
  const view = await show()
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  await view.get(text).trigger('keydown', { key: 'Enter' })
  view.unmount()
  const embedded = await show({ embeddedCompose: true, initialRecipient: number })
  await embedded.get(text).setValue('hello')
  await embedded.get(text).trigger('keydown', { key: 'Enter' })
  expect(embedded.get(sendButton).attributes('disabled')).toBeDefined()
  expect(send).toHaveBeenCalledTimes(1)
  pending.reject(new Error('connection lost'))
  await flushPromises()
  expect(embedded.get(review).text()).toContain('核对原会话')
})

it('never redirects a missing source line or a written draft to a different default', async () => {
  const fromCall = await show({ embeddedCompose: true, initialRecipient: number, contextLineKey: 'missing' })
  await fromCall.get(text).setValue('hello')
  expect(fromCall.get<HTMLInputElement>(sim).element.value).toBe('missing')
  expect(fromCall.get(sendButton).attributes('disabled')).toBeDefined()
  await fromCall.get(text).trigger('keydown', { key: 'Enter' })
  expect(send).not.toHaveBeenCalled()
  const view = await show()
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  selectLine('B')
  await nextTick()
  expect(view.get<HTMLInputElement>(sim).element.value).toBe('A')
  bootstrapResource.data!.lines = bootstrapResource.data!.lines.slice(1)
  await nextTick()
  expect(view.get(sendButton).attributes('disabled')).toBeDefined()
  expect(view.get(schedule).attributes('disabled')).toBeDefined()
  expect(view.get<HTMLInputElement>(sim).element.value).toBe('A')
})

it('requires a deliberate decision on SIM reassignment, even after changing the recipient or editing text', async () => {
  const view = await show()
  await view.get(recipient).setValue(other)
  await view.get(text).setValue('pending')
  bootstrapResource.data!.lines[0]!.iccid = 'changed'
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  await view.get(text).trigger('keydown', { key: 'Enter' })
  expect(send).not.toHaveBeenCalled()
  expect(view.get('.sms-guard').text()).toContain('SIM 信息已变化')
  expect(view.get(schedule).attributes('disabled')).toBeDefined()
  await view.get('.sms-guard button').trigger('click')
  expect(send).not.toHaveBeenCalled()
  await view.get(sendButton).trigger('click')
  expect(send).toHaveBeenCalledExactlyOnceWith({
    to: number, line_id: 'A', thread_key: threads[0]!.key, content: 'hello', request_id: expect.any(String)
  })
})

it('does not erase an identical edit or leak the old send into a new account or line permission scope', async () => {
  const old = Promise.withResolvers<{message: Message}>()
  send.mockReturnValueOnce(old.promise)
  const view = await show()
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  await view.get(sendButton).trigger('click')
  Object.assign(sessionState, { userID: 'another' })
  await nextTick()
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('')
  expect(view.get<HTMLInputElement>(recipient).element.value).toBe('')
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  old.resolve({message})
  await flushPromises()
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('hello')
  send.mockRejectedValueOnce(new Error('offline'))
  await view.get(sendButton).trigger('click')
  await flushPromises()
  expect(view.find(review).exists()).toBe(true)
  const previous = messageThreadReference(threads[0]!.key)
  Object.assign(sessionState, { allowedLineIDs: ['B'] })
  await nextTick()
  expect(view.find(review).exists()).toBe(false)
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('')
  expect(messageThreadKeyFromReference(previous)).toBe('')
  expect(view.get(text).attributes('disabled')).toBeDefined()
})

it('preserves the original line for callback when that SIM goes offline', async () => {
  const view = await show({embeddedThreadKey: threads[0]!.key})
  bootstrapResource.data!.lines = bootstrapResource.data!.lines.slice(1)
  await nextTick()
  await view.get('.test-actions button').trigger('click')
  expect(openDialer).toHaveBeenCalledExactlyOnceWith(number, '', 'A')
})

it('closes a stale scheduling form and refuses a retry when the SIM changes during confirmation', async () => {
  const view = await show()
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  await view.get(schedule).trigger('click')
  expect(view.find('sms-schedule-dialog-stub').exists()).toBe(true)
  bootstrapResource.data!.lines[0]!.iccid = 'replaced'
  await nextTick()
  expect(view.find('sms-schedule-dialog-stub').exists()).toBe(false)
  await view.get('.sms-guard button').trigger('click')
  send.mockRejectedValueOnce(new ApiError('uncertain', 503))
  await view.get(sendButton).trigger('click')
  await flushPromises()
  const check = Promise.withResolvers<boolean>()
  confirm.mockReturnValueOnce(check.promise)
  await view.get(review + ' button:nth-child(2)').trigger('click')
  bootstrapResource.data!.lines[0]!.iccid = 'changed-again'
  check.resolve(true)
  await flushPromises()
  expect(send).toHaveBeenCalledTimes(1)
  await view.get('.sms-guard button').trigger('click')
  expect(view.get(review + ' button:nth-child(2)').attributes('disabled')).toBeDefined()
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('hello')
})

it('keeps the draft if a submission response names the wrong SIM or recipient', async () => {
  send.mockResolvedValueOnce({ message: { ...message, line_id: 'B' }, thread: threads[1] })
  const view = await show()
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  await view.get(sendButton).trigger('click')
  await flushPromises()
  expect(view.get(review).exists()).toBe(true)
  expect(replace).not.toHaveBeenCalled()
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('hello')
})

it('matches the request ID before a more recent identical text and prevents retry after a verified receipt', async () => {
  send.mockRejectedValueOnce(new Error('timeout'))
  const view = await show()
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  await view.get(sendButton).trigger('click')
  await flushPromises()
  const id = send.mock.calls[0]![0].request_id
  const receipt = parseMessage({ ...message, request_id: id, type: 2 })
  expect(receipt.request_id).toBe(id)
  const unrelated = { ...message, request_id: 'different', timestamp: '2026-12-29T08:00:00Z' }
  vi.mocked(gateway.listMessages).mockResolvedValueOnce({
    items: [unrelated, receipt, { ...unrelated, request_id: undefined }],
    meta: { limit: 3, has_more: false, next_cursor: '' }
  })
  await view.get(review + ' button').trigger('click')
  await flushPromises()
  expect(view.get(review).text()).toContain('本次请求的发件记录')
  expect(view.get(review + ' button:nth-child(2)').attributes('disabled')).toBeDefined()
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('hello')
  expect(send).toHaveBeenCalledTimes(1)
})

it('does not clear a retyped reply when a late response arrives in another SIM conversation', async () => {
  const old = Promise.withResolvers<{message: Message}>()
  send.mockReturnValueOnce(old.promise)
  route.query = {}
  route.params.threadRef = messageThreadReference(threads[0]!.key)
  const view = await show()
  await view.get(text).setValue('hello')
  await view.get(sendButton).trigger('click')
  await view.get(text).setValue('hello!')
  await view.get(text).setValue('hello')
  route.params.threadRef = messageThreadReference(threads[1]!.key)
  await nextTick()
  await view.get(text).setValue('another')
  old.resolve({message})
  await flushPromises()
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('another')
  route.params.threadRef = messageThreadReference(threads[0]!.key)
  await nextTick()
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('hello')
  expect(replace).not.toHaveBeenCalled()
})

it('rejects clear invalid syntax, supports service numbers, and excludes unrelated messages from the check', () => {
  for (const value of ['+1 (202) 555-0123','10086','12','2025550123']) expect(validSMSRecipient(value)).toBe(true)
  for (const value of ['+1+23','10086,10010','1','name','12\n34','+1234567890123456']) expect(validSMSRecipient(value)).toBe(false)
  const envelope = smsEnvelope({line_id:'A', to:number, content:'hello'}, 'US')
  expect(latestMatchingSMS([
    {...message, line_id: 'B'}, {...message, peer: other}, {...message, direction: 'incoming'}, {...message, content: 'different'}
  ], envelope)).toBeUndefined()
})

it('does not treat a confirmed fraud refusal as ambiguous or retry a canceled review', async () => {
  send.mockRejectedValueOnce(new ApiError('blocked', 403, 'fraud_guard')).mockRejectedValueOnce(new ApiError('gateway', 502))
  const view = await show()
  await view.get(recipient).setValue(number)
  await view.get(text).setValue('hello')
  await view.get(sendButton).trigger('click')
  await flushPromises()
  expect(view.find('.sms-guard').exists()).toBe(true)
  expect(view.find(review).exists()).toBe(false)
  await view.get(sendButton).trigger('click')
  await flushPromises()
  expect(send.mock.calls[1]![0].request_id).not.toBe(send.mock.calls[0]![0].request_id)
  confirm.mockResolvedValueOnce(false)
  await view.get(review + ' button:nth-child(2)').trigger('click')
  await flushPromises()
  expect(send).toHaveBeenCalledTimes(2)
  await view.get(review + ' button:last-child').trigger('click')
  await flushPromises()
  expect(send).toHaveBeenCalledTimes(2)
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('hello')
  expect(view.get(sendButton).attributes('disabled')).toBeUndefined()
})

it('locates a second search hit on an older page of the open thread without disturbing a draft', async () => {
  const { loadMessages, messagesFor, messagePaginationFor } = await import('../src/state/workspace')
  const key = threads[0]!.key
  route.params.threadRef = messageThreadReference(key)
  route.query = { focus: '2' }
  const latest = { ...message, id: '2', content: 'recent' }
  Object.assign(messagesFor(key), { status: 'ready', data: [latest] })
  Object.assign(messagePaginationFor(key), { hasMore: true, nextCursor: 'earlier' })
  vi.mocked(loadMessages).mockResolvedValueOnce([latest]).mockResolvedValueOnce([latest])
  const view = await show({}, true)
  await view.get(text).setValue('keep draft')
  expect(view.get('.is-search-match').text()).toContain('recent')
  route.query = { focus: '1' }
  await flushPromises()
  expect(gateway.listMessages).toHaveBeenCalledWith(expect.objectContaining({ cursor: 'earlier', line_id: 'A' }))
  expect(view.get('.is-search-match').text()).toContain('hello')
  expect(view.get<HTMLTextAreaElement>(text).element.value).toBe('keep draft')
})
