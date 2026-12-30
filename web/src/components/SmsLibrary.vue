<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import {
  Archive,
  ChevronDown,
  Clipboard,
  Inbox,
  KeyRound,
  ListFilter,
  Search,
  ShieldAlert,
  Sparkles,
  X,
} from '@lucide/vue'
import OverlayDialog from './OverlayDialog.vue'
import SelectControl from './SelectControl.vue'
import { useLibrary } from '../views/messages/libraryActions'
import { countdown, groupMessages, rowBrand, type LibraryView, type LibraryRow } from '../utils/smsLibrary'
import type { BrandIndex, BrandRule } from '../utils/smsInsight'
import type { LineSummary } from '../api/types'
import { lineDisplayLabel } from '../utils/lineIdentity'
import { groupedPhone } from '../utils/homesimDisplay'

const props = defineProps<{ lines: LineSummary[]; line: string; initial: LibraryView; paused: boolean; brands: BrandIndex; brandProblem: boolean }>()
const emit = defineEmits<{ close: []; open: [row: LibraryRow]; groups: [rules: BrandRule[]] }>()
const {
  query,
  w,
  views,
  visible,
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
} = useLibrary(props.line === 'all' ? '' : props.line, props.initial, () => emit('close'))
const icons = {
  all: Inbox,
  inbox: ListFilter,
  vault: KeyRound,
  facts: Sparkles,
  junk: ShieldAlert,
  archive: Archive,
}
function clearFilters() {
  query.line_id = ''
  return reset()
}
const options = (keys: string[]) => [
  { label: w('any'), value: '' },
  ...keys.map((value) => ({ label: w(value), value })),
]
const byLine = computed(() => new Map(props.lines.map((line) => [line.id, lineDisplayLabel(line)])))
const linesOptions = computed(() =>
  [
    ...new Map([
      ...byLine.value,
      ...visible.value.map(
        (r) =>
          [r.line_id, byLine.value.get(r.line_id) || w('unknown') + ' · ' + r.line_id.slice(-5)] as const
      ),
    ]),
  ].map(([value, label]) => ({ value, label }))
)
const topicOptions = computed(() =>
  options([
    'code',
    'security',
    'bank',
    'courier',
    'purchase',
    'travel',
    'bill',
    'carrier',
    'promo',
    'normal',
  ])
)
const purposeOptions = computed(() => options(['login', 'register', 'payment', 'reset', 'other']))
const formats = ['json', 'csv', 'html'].map((value) => ({ value, label: value.toUpperCase() }))
const lists = ['allow', 'block', 'keywords'] as const
const isVault = computed(() => query.view === 'vault')
const byBrand = ref(props.initial === 'inbox')
const brandEditor = ref('')
const brandLabel = ref('')
const showHidden = ref(false)
const scroller = ref<HTMLElement>()
let lastScroll = 0
function locate(row: LibraryRow) {
  lastScroll = scroller.value?.scrollTop ?? 0
  emit('open', row)
}
watch(() => props.paused, async paused => {
  if (!paused) {
    await nextTick()
    if (scroller.value) scroller.value.scrollTop = lastScroll
  }
})
watch(() => query.view, mode => {
  byBrand.value = mode === 'inbox'
  showHidden.value = false
  brandEditor.value = ''
})
const hiddenCount = computed(() => isVault.value ? visible.value.filter(r => !r.details.code).length : 0)
const groups = computed(() => groupMessages(
  hiddenCount.value && !showHidden.value ? visible.value.filter(r => r.details.code) : visible.value,
  query.view, similar.value, isVault.value || byBrand.value ? props.brands : undefined
))
function brand(r: LibraryRow) { return rowBrand(r,props.brands) }
function editBrand(row: LibraryRow) {
  brandEditor.value = row.id
  brandLabel.value = brand(row).name
}
function applyBrand(row: LibraryRow, mode: 'set'|'exclude'|'reset') {
  void correct({ id: row.id, mode, label: mode === 'set' ? brandLabel.value.trim() : '' }, rules => {
    emit('groups', rules)
    brandEditor.value = ''
    byBrand.value = true
    similar.value = false
  })
}
const archive = computed(() => query.view === 'archive')
const hint = computed(() => (query.view === 'all' ? '' : w(query.view + 'Hint')))
const codes = (row: LibraryRow) => countdown(row.expires, now.value)
function name(r: LibraryRow) {
  return r.details.platform || groupedPhone(r.peer)
}
function entered(r: LibraryRow) {
  return r.timestamp ? new Date(r.timestamp).toLocaleString() : '—'
}
</script>

<template>
  <OverlayDialog
    :open="!paused"
    :label="w('title')"
    size="large"
    surface-class="sms-library-modal"
    @close="emit('close')"
  >
    <section class="sms-library">
      <header class="sl-top">
        <span class="sl-symbol"><Inbox :size="22" /></span>
        <div>
          <h2>{{ w('title') }}</h2>
          <small>{{ w('sub') }}</small>
        </div>
        <button class="icon-button" type="button" :aria-label="w('close')" @click="emit('close')">
          <X :size="20" />
        </button>
      </header>
      <nav :aria-label="w('title')">
        <button
          v-for="mode in views"
          :key="mode"
          type="button"
          :disabled="busy"
          :aria-pressed="query.view === mode"
          @click="reset(mode)"
        >
          <component :is="icons[mode]" :size="16" />{{ w(mode) }}
        </button>
      </nav>
      <div ref="scroller" class="sl-content">
        <form v-if="editing" class="sl-rules" @submit.prevent="saveRules">
          <h3>{{ w('rules') }}</h3>
          <p>{{ w('rulesHint') }}</p>
          <div class="sl-grid">
            <label v-for="field in lists" :key="field"
              >{{ w(field)
              }}<textarea v-model="form[field]" rows="6" maxlength="20000" :disabled="busy" />
            </label>
          </div>
          <label class="sl-toggle"
            ><input v-model="form.promotions" class="ui-check" type="checkbox" :disabled="busy" />{{
              w('promotions')
            }}</label
          >
          <label class="sl-toggle"
            ><input v-model="form.auto_clean" class="ui-check" type="checkbox" :disabled="busy" />{{
              w('clean')
            }}</label
          >
          <div class="sl-row">
            <button type="button" class="secondary-button" :disabled="busy" @click="editing = false">
              {{ w('cancel') }}</button
            ><button class="primary-button" type="submit" :disabled="busy">{{ w('save') }}</button>
          </div>
        </form>
        <template v-else>
          <form class="sl-search" @submit.prevent="search()">
            <div class="sl-entry">
              <input
                v-model="query.keyword"
                type="search"
                maxlength="86"
                :aria-label="w('lookup')"
                :placeholder="w('lookup')"
                :disabled="busy"
                autocomplete="off"
              />
              <button
                type="button"
                class="secondary-button"
                :aria-expanded="expanded"
                @click="expanded = !expanded"
              >
                <ListFilter :size="16" />{{ w('filter') }}
              </button>
              <button type="submit" class="primary-button" :disabled="busy" :aria-label="w('go')">
                <Search :size="16" /><span>{{ w('go') }}</span>
              </button>
            </div>
            <div v-if="expanded" class="sl-grid">
              <label
                >{{ w('line')
                }}<SelectControl
                  v-model="query.line_id"
                  :options="[{ value: '', label: w('any') }, ...linesOptions]"
                  :label="w('line')"
                  :disabled="busy"
              /></label>
              <label
                >{{ w('sender')
                }}<input v-model="query.sender" type="search" maxlength="64" :disabled="busy"
              /></label>
              <label v-if="!archive">{{ w('contact') }}
                <input v-model="query.contact" type="search" maxlength="64" autocomplete="off" :disabled="busy" />
              </label>
              <label v-if="!isVault"
                >{{ w('kind')
                }}<SelectControl
                  v-model="query.topic"
                  :options="topicOptions"
                  :label="w('kind')"
                  :disabled="busy"
              /></label>
              <label
                >{{ w('purpose')
                }}<SelectControl
                  v-model="query.purpose"
                  :options="purposeOptions"
                  :label="w('purpose')"
                  :disabled="busy"
              /></label>
              <label>{{ w('from') }}<input v-model="query.since" type="date" :disabled="busy" /></label>
              <label>{{ w('to') }}<input v-model="query.before" type="date" :disabled="busy" /></label>
              <template v-if="!isVault">
                <label
                  >{{ w('min')
                  }}<input v-model="query.min" inputmode="decimal" maxlength="15" :disabled="busy"
                /></label>
                <label
                  >{{ w('max')
                  }}<input v-model="query.max" inputmode="decimal" maxlength="15" :disabled="busy"
                /></label>
              </template>
              <button
                class="text-button"
                type="button"
                :disabled="busy"
                @click="clearFilters"
              >
                {{ w('clear') }}
              </button>
            </div>
          </form>
          <p v-if="hint" class="sl-hint">{{ hint }}</p>
          <div class="sl-row">
            <button type="button" class="text-button" :disabled="busy" @click="editRules">
              {{ w('rules') }}
            </button>
            <label v-if="!isVault && !archive" class="sl-toggle">
              <input v-model="byBrand" class="ui-check" type="checkbox" @change="similar = false" />{{ w('byBrand') }}
            </label>
            <label v-if="!isVault" class="sl-toggle"
              ><input v-model="similar" class="ui-check" type="checkbox" @change="byBrand = false" />{{ w('similar') }}</label
            >
            <span class="sl-push">{{
              dirty
                ? w('pending')
                : visible.length + ' ' + w('count') + ' · ' + w('scanned') + ' ' + scanned
            }}</span>
          </div>
          <p v-if="byBrand" class="sl-hint">{{ w('brandHint') }}</p>
          <p v-if="brandProblem" role="alert" class="sl-red">{{ w('brandProblem') }}</p>
          <button v-if="hiddenCount" type="button" class="text-button" :aria-expanded="showHidden" @click="showHidden=!showHidden">
            {{ w('pastCodes') }} · {{ hiddenCount }} · {{ w(showHidden ? 'collapse' : 'showAll') }}
          </button>
          <details v-if="!isVault" class="sl-tools">
            <summary class="ui-disclosure-summary">
              <Archive :size="15" />{{ w('archive') }} · {{ w('export')
              }}{{ chosen.size ? ' (' + chosen.size + ')' : '' }}<ChevronDown :size="14" />
            </summary>
            <p>{{ w('scope') }}</p>
            <div class="sl-row">
              <button class="secondary-button" type="button" :disabled="!active" @click="selectAll">
                {{ w(chosen.size ? 'none' : 'select') }}
              </button>
              <button
                v-if="!archive"
                class="secondary-button"
                type="button"
                :disabled="!active"
                @click="bulk('archive')"
              >
                {{ w(chosen.size ? 'archiveRows' : 'archiveAll') }}
              </button>
              <template v-else>
                <button class="secondary-button" type="button" :disabled="busy" @click="file?.click()">
                  {{ w('import') }}
                </button>
                <input
                  ref="file"
                  type="file"
                  hidden
                  accept=".json,.csv"
                  :aria-label="w('import')"
                  @change="restore"
                />
                <button
                  class="text-button sl-red"
                  type="button"
                  :disabled="!active || !chosen.size"
                  @click="bulk('purge')"
                >
                  {{ w('purge') }}
                </button>
              </template>
              <SelectControl
                v-model="format"
                :label="w('formats')"
                :options="formats"
                :disabled="busy"
                compact
              />
              <button class="primary-button" type="button" :disabled="!active" @click="bulk('export')">
                {{ w('export') }}
              </button>
            </div>
          </details>
        </template>
        <p v-if="error" class="sl-red" role="alert">{{ error }}</p>
        <p v-if="notice || busy" role="status">{{ notice || w('busy') }}</p>
        <template v-if="!editing">
          <div v-if="!busy && !error && !visible.length" class="sl-empty">
            <component :is="icons[query.view]" :size="29" />
            <span>{{ cursor ? w('incomplete') : w('empty') }}</span>
          </div>
          <section v-for="group in groups" :key="group[0].id" class="sl-group">
            <h3 v-if="isVault || group.length > 1 || (byBrand && brand(group[0]).name)">
              {{ isVault || byBrand ? brand(group[0]).name || groupedPhone(group[0].peer) : w('similar') }} · {{ group.length }}
            </h3>
            <article v-for="row in group" :key="row.id">
              <div class="sl-row">
                <input
                  v-if="!isVault"
                  class="ui-check"
                  type="checkbox"
                  :checked="chosen.has(row.id)"
                  :disabled="!active"
                  :aria-label="w('choose') + ' ' + name(row) + ' ' + entered(row)"
                  @change="toggle(row.id)"
                />
                <b>{{ isVault ? groupedPhone(row.peer) : name(row) }}</b>
                <small v-if="!isVault && row.details.platform">{{ groupedPhone(row.peer) }}</small>
                <span class="sl-push">{{ w(row.direction) }} · {{ entered(row) }}</span>
              </div>
              <div class="sl-tags">
                <span>{{ byLine.get(row.line_id) || w('unknown') + ' · ' + row.line_id.slice(-5) }}</span>
                <span v-for="key in row.details.topics" :key="key">{{ w(key) }}</span>
                <span v-if="row.details.purpose">{{ w(row.details.purpose) }}</span>
                <span v-if="!archive && brand(row).edited">{{ brand(row).name || w('ungrouped') }}</span>
                <span v-if="!archive && row.reason" :class="{ flag: row.junk }">{{ w(row.reason) }}</span>
              </div>
              <div v-if="isVault" class="sl-code">
                <template v-if="validCode(row)">
                  <code>{{ hidden.has(row.id) ? '••••••' : row.details.code }}</code>
                  <small>{{ row.details.explicit_lifetime ? codes(row) : w('unknownValidity') }}</small>
                  <button
                    v-if="hidden.has(row.id)"
                    type="button"
                    class="text-button"
                    @click="hidden.delete(row.id)"
                  >
                    {{ w('copied') }} · {{ w('reveal') }}
                  </button>
                  <button v-else type="button" class="secondary-button" @click="copyCode(row)">
                    <Clipboard :size="15" />{{ w('copy') }}
                  </button>
                </template>
                <span v-else>{{ w(row.details.explicit_lifetime ? 'expired' : 'codeHidden') }}</span>
              </div>
              <template v-else>
                <div v-if="row.details.items?.length" class="sl-row">
                  <button
                    v-for="(item, i) in row.details.items"
                    :key="i"
                    type="button"
                    class="sl-fact"
                    :title="w('copy')"
                    @click="copy(item.value)"
                  >
                    {{ w(item.kind) }} <b>{{ item.value }}</b
                    ><Clipboard :size="13" />
                  </button>
                </div>
                <p class="sl-body">{{ row.content }}</p>
                <div v-if="!archive" class="sl-row">
                  <button type="button" class="text-button" :disabled="busy || dirty" @click="locate(row)">
                    {{ w('open') }}
                  </button>
                  <template v-if="row.direction === 'incoming'">
                    <button type="button" class="text-button" :disabled="busy || dirty" @click="editBrand(row)">
                      {{ w('editBrand') }}
                    </button>
                    <button
                      v-if="row.reason === 'manual' || row.reason === 'restored'"
                      type="button"
                      class="text-button"
                      :disabled="busy"
                      @click="mark(row, 'auto')"
                    >
                      {{ w('auto') }}
                    </button>
                    <button
                      type="button"
                      class="text-button"
                      :disabled="busy"
                      @click="mark(row, row.junk ? 'keep' : 'junk')"
                    >
                      {{ w(row.junk ? 'restore' : 'tag') }}
                    </button>
                  </template>
                </div>
                <form v-if="!archive && brandEditor === row.id && row.direction === 'incoming'" class="sl-brand-editor" @submit.prevent="applyBrand(row, 'set')">
                  <p class="sl-hint">{{ w('brandScope') }}</p>
                  <div class="sl-entry">
                    <input v-model="brandLabel" type="text" maxlength="32" autocomplete="off" :aria-label="w('brandLabel')" :placeholder="w('brandLabel')" :disabled="busy" />
                    <button type="submit" class="primary-button" :disabled="busy || !brandLabel.trim()">{{ w('applyBrand') }}</button>
                  </div>
                  <div class="sl-row">
                    <button v-if="brand(row).name" type="button" class="text-button" :disabled="busy" @click="applyBrand(row,'exclude')">{{ w('ungroup') }}</button>
                    <button v-if="brand(row).edited" type="button" class="text-button" :disabled="busy" @click="applyBrand(row,'reset')">{{ w('undoBrand') }}</button>
                    <button type="button" class="text-button" :disabled="busy" @click="brandEditor=''">{{ w('cancel') }}</button>
                  </div>
                </form>
              </template>
            </article>
          </section>
          <button
            v-if="cursor"
            type="button"
            class="secondary-button sl-more"
            :disabled="busy || dirty"
            @click="search(true)"
          >
            {{ w('more') }}
          </button>
          <small v-else-if="!busy && visible.length">{{ w('allDone') }}</small>
        </template>
      </div>
    </section>
  </OverlayDialog>
</template>

<style scoped>
:global(.overlay-dialog.sms-library-modal) {
  --overlay-width: 880px;
}
.sms-library {
  display: flex;
  flex-direction: column;
  min-width: 0;
  max-height: calc(100dvh - 54px);
  height: min(810px, calc(100dvh - 54px));
  font-size: 0.9rem;
  line-height: 1.45;
}
.sl-top,
.sl-row,
nav,
summary,
.sl-code,
.sl-entry,
.sl-fact,
nav button,
.sl-toggle {
  display: flex;
  align-items: center;
  gap: 10px;
}
.sl-top {
  padding: 20px 22px 14px;
}
.sl-top div {
  flex: 1;
}
.sl-top h2 {
  font-size: 1.2rem;
}
.sl-top h2,
h3,
p {
  margin: 0;
}
.sl-symbol,
.sl-fact,
.sl-code {
  border-radius: 12px;
  color: var(--accent-strong);
  background: var(--accent-soft);
  padding: 12px;
  display: flex;
}
nav {
  padding: 0 18px 10px;
  gap: 5px;
  border-bottom: 1px solid var(--border);
  overflow: auto;
  flex: none;
}
nav button {
  background: transparent;
  border: 1px solid transparent;
  justify-content: center;
  flex: 1;
  cursor: pointer;
  padding: 9px 11px;
  border-radius: 10px;
  color: var(--muted-strong);
  white-space: nowrap;
  font-weight: 600;
  gap: 6px;
}
nav button:hover:not(:disabled) {
  background: var(--accent-soft);
}
nav button[aria-pressed='true'] {
  border-color: var(--accent-border);
  color: var(--accent-strong);
  background: var(--accent-soft);
}
.sl-content {
  padding: 17px 22px 24px;
  overflow-y: auto;
  overscroll-behavior: contain;
  min-height: 0;
  scrollbar-gutter: stable;
}
.sl-content > * + *,
.sl-rules > * + * {
  margin-top: 13px;
}
.sl-search {
  display: grid;
  gap: 13px;
}
.sl-brand-editor { display:grid; gap:8px; padding:12px; border-radius:12px; background:var(--surface-subtle); }
.sl-brand-editor .sl-entry { flex-wrap: wrap; }
.sl-brand-editor .sl-entry input { flex: 1 1 130px; }
.sl-entry input {
  flex: 1;
  min-width: 0;
}
.sl-entry button {
  flex: none;
}
.sl-grid {
  display: grid;
  gap: 12px;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 205px), 1fr));
}
.sl-grid label {
  display: grid;
  gap: 5px;
  font-size: 0.82rem;
  min-width: 0;
}
.sl-grid input,
textarea {
  min-width: 0;
  width: 100%;
}
.sl-entry input,
.sl-grid input {
  border: 1px solid var(--border);
  border-radius: var(--radius-control);
  background: var(--surface);
  min-height: 40px;
  padding: 8px 11px;
  color: var(--text);
  font: inherit;
}
.sl-entry input:focus,
.sl-grid input:focus {
  outline: 2px solid var(--accent-border-strong);
  outline-offset: 1px;
}
.sl-entry input::placeholder {
  color: var(--muted-strong);
}
.sl-content > small {
  display: block;
  margin-top: 12px;
}
.sl-fact {
  border: 1px solid var(--accent-border);
  cursor: pointer;
}
.sl-grid textarea {
  resize: vertical;
}
.sl-toggle {
  gap: 6px;
  cursor: pointer;
}
.sl-row,
.sl-code {
  flex-wrap: wrap;
  overflow-wrap: anywhere;
}
small,
.sl-push,
.sl-hint,
.sl-tools p,
.sl-rules p {
  font-size: 0.83rem;
  color: var(--muted-strong);
  line-height: 1.65;
}
.sl-push {
  margin-left: auto;
}
.sl-tools {
  border-block: 1px solid var(--border);
  padding: 9px 0;
}
.sl-tools p {
  margin: 7px 0;
}
.sl-tools :deep(.select-control) {
  min-width: 100px;
  width: auto;
}
.sl-group {
  border: 1px solid var(--border);
  border-radius: 14px;
  overflow: hidden;
  overflow-wrap: anywhere;
}
.sl-group h3 {
  font-size: 0.9rem;
  padding: 10px 16px;
  background: var(--accent-soft);
  color: var(--accent-strong);
}
article {
  display: grid;
  gap: 9px;
  padding: 14px 16px;
  content-visibility: auto;
  contain-intrinsic-block-size: auto 180px;
}
article + article {
  border-top: 1px solid var(--border);
}
.sl-body {
  line-height: 1.7;
  white-space: pre-wrap;
}
.sl-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 0.77rem;
  color: var(--muted-strong);
}
.sl-tags span {
  border: 1px solid var(--border);
  padding: 2px 7px;
  border-radius: 7px;
}
.sl-red,
.flag {
  color: var(--danger);
}
.sl-code {
  justify-content: space-between;
}
.sl-code code {
  font-size: 1.3rem;
  letter-spacing: 0.06em;
  font-weight: 650;
}
.sl-fact {
  padding: 7px 10px;
  border-radius: 9px;
}
.sl-empty {
  display: grid;
  justify-items: center;
  gap: 12px;
  padding: 48px;
  color: var(--muted-strong);
}
.sl-more {
  width: 100%;
}
@media (max-width: 560px) {
  .sms-library {
    height: 100dvh;
    max-height: calc(100dvh - 28px);
  }
  .sl-top {
    padding: 14px;
  }
  .sl-symbol,
  .sl-entry button span,
  .sl-top small {
    display: none;
  }
  nav {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    padding: 0 10px 9px;
  }
  nav button {
    justify-content: center;
    padding: 9px 3px;
    font-size: 0.8rem;
    white-space: normal;
  }
  .sl-content {
    padding: 12px;
    scrollbar-gutter: auto;
  }
  .sl-entry {
    gap: 5px;
  }
  .sl-entry button {
    padding-inline: 10px;
  }
  .sl-push {
    margin: 0;
  }
  .sl-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .sl-rules .sl-grid {
    grid-template-columns: 1fr;
  }
  article {
    padding: 12px;
  }
  .sl-top h2 {
    font-size: 1.06rem;
  }
}
</style>
