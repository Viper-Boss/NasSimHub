import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { readQueue, scope, update } from './api'
import { itemKey, type Action, type Count, type Filter, type Item, type Source } from './model'
import { useFeed } from './useFeed'

const defaults = (): Filter => ({ bucket: 'open', line_id: '', kind: '', search: '', page: 0 })

export function useBoard(startLater = false) {
  const filters = shallowRef<Filter>({ ...defaults(), bucket: startLater ? 'later' : 'open' })
  const search = ref('')
  const choosing = ref(false)
  const checked = ref<string[]>([])
  const scheduling = shallowRef<Item[]>([])
  const saving = ref(false)
  const notice = ref<'completed' | 'scheduled' | 'restored' | 'stale' | 'saveError' | ''>('')
  const undo = shallowRef<Source[]>([])
  const counts = shallowRef<Count[]>([])
  let debounce: ReturnType<typeof setTimeout> | undefined
  let version = 0

  function resetSelection() {
    checked.value = []
    scheduling.value = []
    choosing.value = false
  }
  function clearNotice() {
    notice.value = ''
    undo.value = []
  }
  function reset() {
    version++
    clearTimeout(debounce)
    search.value = ''
    filters.value = defaults()
    counts.value = []
    clearNotice()
    resetSelection()
    saving.value = false
  }
  watch(scope, reset, { flush: 'sync' })
  onScopeDispose(() => {
    version++
    clearTimeout(debounce)
  })

  const paused = () => saving.value || choosing.value || !!scheduling.value.length
  const feed = useFeed(signal => readQueue(signal, filters.value), 60_000, { history: true, paused })
  watch(feed.data, page => { if (page) counts.value = page.counts })
  watch(feed.error, failed => { if (failed) counts.value = [] })
  const rows = computed(() => feed.data.value?.rows ?? [])
  const selected = computed(() => rows.value.filter(row => checked.value.includes(itemKey(row))))
  const allChecked = computed(() => rows.value.length > 0 && selected.value.length === rows.value.length)
  const last = ref<HTMLElement>()

  function filter(patch: Partial<Filter>) {
    if (saving.value) return
    clearTimeout(debounce)
    const previous = filters.value
    filters.value = { ...previous, search: search.value.trim(), page: 0, ...patch }
    clearNotice()
    feed.clear()
    const wasPaused = paused()
    resetSelection()
    if (!wasPaused) void feed.reload()
    if (patch.page !== undefined) last.value?.scrollIntoView({ block: 'nearest' })
  }
  function searchFor(value: string) {
    if (saving.value) return
    search.value = value
    clearTimeout(debounce)
    if (!value) filter({})
    else debounce = setTimeout(() => filter({}), 280)
  }
  function resetFilters() {
    search.value = ''
    filter({ line_id: '', kind: '' })
  }
  function toggleSelect() {
    clearTimeout(debounce)
    search.value = filters.value.search
    if (choosing.value) resetSelection()
    else choosing.value = true
  }
  function selectPage() {
    checked.value = allChecked.value ? [] : rows.value.map(itemKey)
  }
  function schedule(targets: Item[]) {
    clearTimeout(debounce)
    search.value = filters.value.search
    scheduling.value = targets.slice()
  }
  async function save(action: Action, targets: Source[], due = 0) {
    if (saving.value || !scope.value || !targets.length) return
    const id = ++version
    clearTimeout(debounce)
    search.value = filters.value.search
    saving.value = true
    clearNotice()
    try {
      await update(action, targets, due)
      if (version !== id) return
      notice.value = action === 'done' ? 'completed' : action === 'restore' ? 'restored' : 'scheduled'
      // Only offer one-click undo for Open. Reopening an already scheduled
      // item would silently discard its previous reminder time.
      if (action === 'done' && filters.value.bucket === 'open') {
        undo.value = targets.map(({ kind, id, revision }) => ({ kind, id, revision: revision + 1 }))
      }
    } catch (e) {
      if (version !== id) return
      notice.value = (e as { status?: number })?.status === 409 ? 'stale' : 'saveError'
    } finally {
      if (version === id) {
        resetSelection()
        feed.clear()
        saving.value = false // unpausing schedules a fresh read, including after uncertain writes
      }
    }
  }
  return {
    filters, search, filter, searchFor, resetFilters, ...feed, counts, rows, last,
    choosing, checked, selected, allChecked, toggleSelect, selectPage,
    scheduling, schedule, saving, save, undo, notice, clearNotice
  }
}
