import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { gateway } from '../src/api/client'
import type { Message, MessageThread, Page } from '../src/api/types'
import {
  messageComposeContextFromReference, messageComposeRoute,
  messageThreadKeyFromReference, messageThreadReference
} from '../src/router/messageRoute'
import { playOutgoingMessageSound } from '../src/state/browserSounds'
import {
  messageResources, refreshThreads, resetWorkspaceState, sendMessage, threadsResource
} from '../src/state/workspace'

vi.mock('../src/state/browserSounds', () => ({ playOutgoingMessageSound: vi.fn() }))

const input = { line_id: 'line', to: '+12025550123', content: 'previous account' }
const message = {
  id: '1', line_id: input.line_id, peer: input.to, direction: 'outgoing',
  timestamp: '2026-12-29T01:00:00Z', content: input.content, delivery_status: 'submitted'
} as Message
const key = input.line_id + '|' + input.to
const thread = { key, line_id: input.line_id, peer: input.to } as MessageThread
const page = { items: [thread], meta: { limit: 1, has_more: false, next_cursor: '' } }
const newAccountThread = () => ({ ...thread, last_content: 'new account' })

beforeEach(() => {
  resetWorkspaceState()
  vi.mocked(playOutgoingMessageSound).mockClear()
  vi.spyOn(gateway, 'sendMessage').mockResolvedValue(message)
  vi.spyOn(gateway, 'listThreads').mockResolvedValue(page)
})
afterEach(resetWorkspaceState)

it('rejects a response for a different request before updating the thread or playing the sent sound', async () => {
  vi.mocked(gateway.sendMessage).mockResolvedValueOnce({ ...message, request_id: 'not-this-request' })
  await expect(sendMessage({ ...input, request_id: 'this-request' })).rejects.toMatchObject({ code: 'invalid_response' })
  expect(playOutgoingMessageSound).not.toHaveBeenCalled()
  expect(gateway.listThreads).not.toHaveBeenCalled()
  expect(messageResources[key]).toBeUndefined()
})

it('clears opaque route indexes and the tab cache without touching unrelated storage', () => {
  sessionStorage.setItem('other-app', 'untouched')
  const ref = messageThreadReference(key)
  const compose = messageComposeRoute({ recipient: input.to, name: 'Private name', lineKey: input.line_id }).query!.compose
  expect(messageComposeContextFromReference(compose)?.name).toBe('Private name')
  expect(messageThreadKeyFromReference(ref)).toBe(key)
  resetWorkspaceState()
  expect(messageComposeContextFromReference(compose)).toBeUndefined()
  expect(messageThreadKeyFromReference(ref)).toBe('')
  expect(sessionStorage.getItem('modemdeck:message-route-references:v1')).toBeNull()
  expect(sessionStorage.getItem('other-app')).toBe('untouched')
  expect(messageThreadReference(key)).not.toBe(ref)
  sessionStorage.removeItem('other-app')
})

it('drops a late send before it can play a sound or refresh the next account', async () => {
  const pending = Promise.withResolvers<Message>()
  vi.mocked(gateway.sendMessage).mockReturnValueOnce(pending.promise)
  const old = sendMessage(input)
  resetWorkspaceState()
  threadsResource.data = [newAccountThread()]
  pending.resolve(message)
  expect((await old).thread).toBeUndefined()
  expect(playOutgoingMessageSound).not.toHaveBeenCalled()
  expect(gateway.listThreads).not.toHaveBeenCalled()
  expect(messageResources[key]).toBeUndefined()
  expect(threadsResource.data[0]?.last_content).toBe('new account')
})

it('never appends a previous account’s SMS to the same peer after a pending refresh', async () => {
  const pending = Promise.withResolvers<Page<MessageThread>>()
  const newer = Promise.withResolvers<Page<MessageThread>>()
  vi.mocked(gateway.listThreads).mockReturnValueOnce(pending.promise).mockReturnValueOnce(newer.promise)
  const old = sendMessage(input)
  await vi.waitFor(() => expect(gateway.listThreads).toHaveBeenCalledOnce())
  resetWorkspaceState()
  threadsResource.data = [newAccountThread()]
  const current = refreshThreads()
  pending.resolve(page)
  expect((await old).thread).toBeUndefined()
  expect(messageResources[key]).toBeUndefined()
  expect(threadsResource.data[0]?.last_content).toBe('new account')
  expect(refreshThreads()).toBe(current)
  newer.resolve({ ...page, items: [newAccountThread()] })
  await current
  expect(gateway.listThreads).toHaveBeenCalledTimes(2)
})
