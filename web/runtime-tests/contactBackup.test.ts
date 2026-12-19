import { expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import messages from '../src/i18n/locales/zh-CN'
import ContactBackupButton from '../src/components/ContactBackupButton.vue'
import { listContactBackups } from '../src/api/contactBackups'
import { loadMoreContacts, saveContact } from '../src/state/workspace'

vi.mock('../src/api/client', () => ({
  fixtureMode: false,
  backupContactsToNAS: vi.fn(async () => ({ filename: 'first.json', count: 2, directory: '' }))
}))
vi.mock('../src/api/contactBackups', () => ({
  listContactBackups: vi.fn(),
  readContactBackup: vi.fn(async () => [{ display_name: 'Tester', phones: [{ canonical_e164: '+12025550123' }] }])
}))
vi.mock('../src/state/confirmation', () => ({ requestConfirmation: vi.fn(async () => true) }))
vi.mock('../src/state/workspace', () => ({
  bootstrapResource: { data: null },
  contactsResource: { data: [], status: 'ready' },
  contactsPagination: { hasMore: true, nextCursor: 'page2', generation: 1 },
  loadBootstrap: vi.fn(),
  loadContacts: vi.fn(async () => []),
  loadMoreContacts: vi.fn(async () => null),
  saveContact: vi.fn()
}))

const entry = { filename: 'first.json', created_at: '', size_bytes: 100 }
async function mountBackup() {
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': messages } })
  const wrapper = mount(ContactBackupButton, { global: { plugins: [i18n] } })
  await flushPromises()
  return wrapper
}

it('offers the very first backup for restore immediately after saving', async () => {
  vi.mocked(listContactBackups).mockResolvedValueOnce([]).mockResolvedValueOnce([entry])
  const panel = await mountBackup()
  const restore = panel.get('.homesim-contact-backup__pick > button')
  expect(restore.attributes('disabled')).toBeDefined()
  await panel.get('.homesim-contact-backup > button').trigger('click')
  await flushPromises()
  expect(restore.attributes('disabled')).toBeUndefined()
  expect(panel.get('[role=status]').text()).toContain(entry.filename)
  panel.unmount()
})

it('does not import a single row against an incomplete contact list', async () => {
  vi.mocked(listContactBackups).mockResolvedValueOnce([entry])
  const panel = await mountBackup()
  await panel.get('.homesim-contact-backup__pick > button').trigger('click')
  await flushPromises()
  expect(loadMoreContacts).toHaveBeenCalledOnce()
  expect(saveContact).not.toHaveBeenCalled()
  expect(panel.find('[role=alert]').exists()).toBe(true)
  panel.unmount()
})
