import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { messageLibrary, type LibraryCommand } from '../../api/smsLibrary'
import {
  archiveFields,
  batches,
  countdown,
  dayBoundary,
  expireCodes,
  exportMessages,
  importMessages,
  type LibraryRow,
  type LibraryView,
  type LibraryQuery,
  type ArchiveRecord,
  type ExportKind,
  type RuleSettings,
} from '../../utils/smsLibrary'
import { libraryText, type LibraryKey } from '../../i18n/smsLibrary'
import { requestConfirmation } from '../../state/confirmation'
import { sessionState } from '../../state/session'

const views: LibraryView[] = ['all', 'inbox', 'vault', 'facts', 'junk', 'archive']
const emptyRules = (): RuleSettings => ({
  allow: [],
  block: [],
  keywords: [],
  promotions: false,
  auto_clean: true,
})
const blank = (view: LibraryView, line: string): LibraryQuery => ({
  view,
  line_id: line,
  keyword: '',
  sender: '',
  contact: '',
  since: '',
  before: '',
  min: '',
  max: '',
  topic: '',
  purpose: '',
})
const fileLimit = 32 * 1024 * 1024
class SizeLimit extends Error {}
const textList = (s: string) => [
  ...new Set(
    s
      .split(/\r?\n/)
      .map((t) => t.trim())
      .filter(Boolean)
  ),
]
export function useLibrary(line: string, initial: LibraryView, close: () => void) {
  const { locale } = useI18n()
  const w = (key: LibraryKey | string) => libraryText(locale.value, key as LibraryKey)
  const query = reactive(blank(initial, line))
  const applied = shallowRef<LibraryQuery>()
  const cursor = ref('')
  const scanned = ref(0)
  const rows = shallowRef<LibraryRow[]>([])
  const settings = ref(emptyRules())
  const editing = ref(false)
  const form = reactive({ allow: '', block: '', keywords: '', promotions: false, auto_clean: true })
  const expanded = ref(false)
  const busy = ref(false)
  const error = ref('')
  const notice = ref('')
  const similar = ref(initial === 'junk')
  const hidden = reactive(new Set<string>())
  const chosen = reactive(new Set<string>())
  const file = ref<HTMLInputElement>()
  const format = ref<ExportKind>('json')
  const now = ref(Date.now())
  let skew = 0,
    timer: number,
    unmounted = false,
    serverAt = 0,
    origin = 0
  const serverTime = () => Math.max(now.value, Date.now() + skew, serverAt + performance.now() - origin)
  function tick() {
    if (query.view !== 'vault' || !serverAt || unmounted) return
    now.value = serverTime()
    rows.value = expireCodes(rows.value, now.value, settings.value.auto_clean)
  }
  const signal = new AbortController()
  const current = () => !unmounted && !signal.signal.aborted
  function dispose() {
    unmounted = true
    signal.abort()
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', tick)
    window.removeEventListener('pageshow', tick)
    rows.value = []
    chosen.clear()
    hidden.clear()
    settings.value = emptyRules()
  }
  watch(
    () =>
      [sessionState.userID, sessionState.status, sessionState.role, ...sessionState.allowedLineIDs].join(
        '\0'
      ),
    () => {
      dispose()
      close()
    },
    { flush: 'sync' }
  )
  onBeforeUnmount(dispose)
  const snapshot = () => {
    const since = dayBoundary(query.since),
      before = dayBoundary(query.before, true)
    if (
      (since && before && since >= before) ||
      (query.min && query.max && Number(query.min) > Number(query.max)) ||
      [query.min, query.max].some((v) => v && !/^\d{1,12}(?:\.\d{1,2})?$/.test(v))
    )
      throw new Error('range')
    return { ...query, since, before }
  }
  const dirty = computed(() => {
    try {
      return JSON.stringify(snapshot()) !== JSON.stringify(applied.value)
    } catch {
      return true
    }
  })
  const visible = computed(() => rows.value)
  const active = computed(() => !dirty.value && !busy.value && (!!rows.value.length || !!cursor.value))
  const validCode = (row: LibraryRow) => !!row.details.code && !!countdown(row.expires, serverTime())
  async function call(cmd: LibraryCommand) {
    if (!current()) throw new Error('closed')
    const page = await messageLibrary(cmd, signal.signal)
    if (!current()) throw new Error('closed')
    return page
  }
  async function work(task: () => Promise<void>, fallback: LibraryKey = 'fail') {
    if (busy.value || !current()) return
    busy.value = true
    error.value = ''
    notice.value = ''
    try {
      await task()
    } catch (e) {
      if (current()) error.value = e instanceof SizeLimit ? w('tooLarge') : w(fallback)
    } finally {
      busy.value = false
    }
  }
  async function read(append = false) {
    if (!append) {
      const next = snapshot()
      rows.value = []
      chosen.clear()
      cursor.value = ''
      scanned.value = 0
      applied.value = next
    }
    if (!applied.value) return
    let attempts = 0
    const existing = rows.value.length
    // Continue through empty, filtered pages, with a finite UI work budget.
    do {
      const previous = cursor.value
      const page = await call({ action: 'search', query: { ...applied.value, cursor: previous } })
      if (page.next && previous && BigInt(page.next) >= BigInt(previous)) throw new Error('cursor')
      settings.value = page.rules
      const at = Date.parse(page.now)
      if (!Number.isFinite(at)) throw new Error('clock')
      const floor = serverAt ? serverTime() : at
      serverAt = Math.max(floor, at)
      origin = performance.now()
      skew = serverAt - Date.now()
      now.value = serverAt
      rows.value = [...rows.value, ...page.rows]
      tick()
      cursor.value = page.next || ''
      scanned.value += page.scanned
      attempts++
    } while (rows.value.length === existing && cursor.value && attempts < 8)
  }
  function search(append = false) {
    if (busy.value) return
    try {
      snapshot()
    } catch {
      error.value = w('invalid')
      return
    }
    return work(() => read(append))
  }
  function reset(next: LibraryView = query.view) {
    if (busy.value) return
    Object.assign(query, blank(next, query.line_id))
    editing.value = false
    similar.value = next === 'junk'
    if (next === 'vault') expanded.value = false
    return search()
  }
  function editRules() {
    if (busy.value) return
    const r = settings.value
    Object.assign(form, {
      ...r,
      allow: (r.allow || []).join('\n'),
      block: (r.block || []).join('\n'),
      keywords: (r.keywords || []).join('\n'),
    })
    editing.value = true
  }
  const saveRules = () =>
    work(async () => {
      await call({
        action: 'rules',
        rules: {
          ...form,
          allow: textList(form.allow),
          block: textList(form.block),
          keywords: textList(form.keywords),
        },
      })
      editing.value = false
      await read()
      notice.value = w('saved')
    })
  async function copy(value: string, id?: string) {
    error.value = ''
    try {
      await navigator.clipboard.writeText(value)
      if (id) hidden.add(id)
      else notice.value = w('copiedOk')
    } catch {
      error.value = w('copyFailure')
    }
  }
  function copyCode(r: LibraryRow) {
    if (validCode(r) && r.details.code) return copy(r.details.code, r.id)
  }
  const mark = (row: LibraryRow, action: 'keep' | 'auto' | 'junk') =>
    work(async () => {
      await call({ action, ids: [row.id] })
      await read()
    })
  const correct = (correction: Extract<LibraryCommand, { action: 'brand' }>['correction'],
    apply: (result: NonNullable<Awaited<ReturnType<typeof call>>['brands']>) => void) =>
    work(async () => {
      const result = await call({ action: 'brand', correction })
      apply(result.brands || [])
      notice.value = w('saved')
    })
  function toggle(id: string) {
    if (chosen.has(id)) chosen.delete(id)
    else chosen.add(id)
  }
  function selectAll() {
    if (chosen.size) {
      chosen.clear()
      return
    }
    rows.value.forEach((r) => chosen.add(r.id))
  }
  async function collect() {
    const scope = applied.value
    if (!scope || scope.view === 'vault' || dirty.value) throw new Error('selection')
    const records = rows.value.filter((r) => !chosen.size || chosen.has(r.id))
    let after = chosen.size ? '' : cursor.value
    let bytes = 0
    const encoder = new TextEncoder()
    const check = (chunk: LibraryRow[]) => {
      for (const item of chunk) bytes += encoder.encode(JSON.stringify(archiveFields(item))).length + 1
      if (records.length > 25000 || bytes > fileLimit) throw new SizeLimit()
    }
    check(records)
    while (after) {
      const page = await call({ action: 'search', query: { ...scope, cursor: after } })
      if (page.next && BigInt(page.next) >= BigInt(after)) throw new Error('cursor')
      records.push(...page.rows)
      check(page.rows)
      after = page.next || ''
      notice.value = w('busy') + ' · ' + records.length
    }
    return records
  }
  function saveFile(rows: LibraryRow[]) {
    const types = { html: 'text/html', csv: 'text/csv', json: 'application/json' }
    const data = exportMessages(rows, format.value, w('title'))
    const blob = new Blob([data], { type: types[format.value] + ';charset=utf-8' })
    if (blob.size > fileLimit) throw new SizeLimit()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'NasSimHub-SMS-' + new Date().toISOString().slice(0, 10) + '.' + format.value
    a.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 30000)
  }
  async function execute(action: 'archive' | 'purge' | 'restore', parts: (string[] | ArchiveRecord[])[]) {
    let kept = 0,
      duplicate = 0
    const progress = () => w('done') + ' ' + kept + ' · ' + w('dupes') + ' ' + duplicate
    try {
      for (const part of parts) {
        const p = await call(
          action === 'restore'
            ? { action, records: part as ArchiveRecord[] }
            : { action, ids: part as string[] }
        )
        kept += p.count
        duplicate += p.duplicates
        notice.value = progress()
      }
    } catch (e) {
      if (kept) notice.value = progress() + ' · ' + w('partial')
      throw e
    }
    if (action !== 'archive') await read()
    chosen.clear()
    notice.value = progress()
  }
  const bulk = (action: 'archive' | 'purge' | 'export') =>
    work(async () => {
      if (action === 'purge' && !chosen.size) return
      const records = await collect()
      if (!records.length) {
        notice.value = w('empty')
        return
      }
      const yes = await requestConfirmation({
        title: w(action) + ' · ' + records.length,
        message: w(action === 'purge' ? 'removeHint' : action === 'export' ? 'privacy' : 'archiveHint'),
        confirmLabel: w(action === 'export' ? 'download' : action),
        tone: action === 'purge' ? 'danger' : 'default',
      })
      notice.value = ''
      if (!yes || !current()) return
      if (action === 'export') {
        saveFile(records)
        notice.value = w('done') + ' · ' + records.length
        return
      }
      const parts: string[][] = []
      for (let i = 0; i < records.length; i += 250) parts.push(records.slice(i, i + 250).map((r) => r.id))
      await execute(action, parts)
    })
  const restore = () =>
    work(async () => {
      const selected = file.value?.files?.[0]
      if (file.value) file.value.value = ''
      if (!selected) return
      if (selected.size > fileLimit) throw new SizeLimit()
      const data = importMessages(await selected.text())
      if (!current() || !data.length) throw new Error('file')
      if (
        !(await requestConfirmation({
          title: w('import') + ' · ' + data.length,
          message: w('importHint'),
          confirmLabel: w('import'),
        }))
      )
        return
      if (current()) await execute('restore', batches(data))
    }, 'badFile')
  onMounted(() => {
    timer = window.setInterval(tick, 1000)
    document.addEventListener('visibilitychange', tick)
    window.addEventListener('pageshow', tick)
    void search()
  })
  return {
    query,
    w,
    views,
    visible,
    applied,
    cursor,
    scanned,
    correct,
    editing,
    form,
    expanded,
    busy,
    error,
    notice,
    similar,
    hidden,
    chosen,
    file,
    format,
    now,
    dirty,
    active,
    validCode,
    search,
    reset,
    editRules,
    saveRules,
    copy,
    copyCode,
    mark,
    toggle,
    selectAll,
    bulk,
    restore,
  }
}
