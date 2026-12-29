<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import {
  AlarmClock, CardSim, Check, CheckCheck, CheckSquare, ChevronLeft, ChevronRight,
  CircleCheck, CircleHelp, Inbox, ListChecks, RefreshCw, Search, Undo2, X
} from '@lucide/vue'
import { bootstrapResource } from '../../state/workspace'
import { scope } from './api'
import { useWords } from './copy'
import { useBoard } from './useBoard'
import { buckets, countLines, countOf, itemKey, kinds, pageSize, type Item } from './model'
import { describeLine, useStamp } from './presentation'
import FollowupRow from './FollowupRow.vue'
import ScheduleReminder from './ScheduleReminder.vue'

const w = useWords()
const stamp = useStamp()
const icons = { open: Inbox, later: AlarmClock, done: CircleCheck }
const {
  filters, search, filter, searchFor, resetFilters, data, error, loading, reload, now, counts, rows, last,
  choosing, checked, selected, allChecked, toggleSelect, selectPage,
  scheduling, schedule, saving, save, undo, notice, clearNotice
} = useBoard(useRoute().query.bucket === 'later')
const lines = computed(() => {
  const live = bootstrapResource.data?.lines.map(line => line.id) ?? []
  const lineIds = filters.value.line_id ? [...live, filters.value.line_id] : live
  return countLines(counts.value, filters.value.bucket, lineIds).map(({ id, total }) => ({
    ...describeLine(id, w.value.noLine), total
  }))
})
const pages = computed(() => Math.ceil((data.value?.total ?? 0) / pageSize))
const visibleKinds = computed(() => kinds.filter(kind =>
  kind !== 'call' || filters.value.kind === kind || countOf(counts.value, filters.value.bucket, filters.value.line_id, kind) > 0
))
const hasFilter = computed(() => !!(filters.value.kind || filters.value.line_id || filters.value.search))
const empty = computed(() => {
  if (hasFilter.value) return w.value.noResults
  if (filters.value.bucket === 'later') return w.value.noLater
  return filters.value.bucket === 'done' ? w.value.noDone : w.value.empty
})
function toggle(row: Item) {
  const key = itemKey(row)
  checked.value = checked.value.includes(key) ? checked.value.filter(id => id !== key) : [...checked.value, key]
}
function searchInput(event: Event) {
  if (!(event as InputEvent).isComposing) searchFor((event.target as HTMLInputElement).value)
}
</script>

<template>
  <section class="board" :aria-label="w.title">
    <header class="top">
      <div><h2><ListChecks :size="22" />{{ w.title }}</h2><p>{{ w.personal }}</p></div>
      <button type="button" class="tool refresh" :disabled="!scope || saving || choosing || loading" @click="reload">
        <RefreshCw :size="15" :class="{ spin: loading }" />{{ w.refresh }}
      </button>
    </header>
    <div v-if="!scope" class="state">{{ w.demo }}</div>
    <template v-else>
      <div class="groups" role="group" :aria-label="w.title">
        <button v-for="id in buckets" :key="id" :class="['group', id]" type="button"
          :aria-pressed="filters.bucket === id" :disabled="saving" @click="filter({ bucket: id })">
          <span class="symbol"><component :is="icons[id]" :size="20" /></span>
          <span>{{ w[id] }}</span>
          <strong>{{ error || (!data && !counts.length) ? '—' : countOf(counts, id, filters.line_id) }}</strong>
        </button>
      </div>
      <div class="workspace">
        <aside class="side">
          <h3><CardSim :size="16" />{{ w.lines }}</h3>
          <div class="choices">
            <button type="button" :aria-pressed="!filters.line_id" :disabled="saving" @click="filter({ line_id: '' })">
              <span>{{ w.allLines }}</span><b>{{ error || (!data && !counts.length) ? '—' : countOf(counts, filters.bucket) }}</b>
            </button>
            <button v-for="line in lines" :key="line.id" type="button" :aria-pressed="filters.line_id === line.id"
              :disabled="saving" @click="filter({ line_id: line.id })">
              <i :style="{ background: line.color }"></i>
              <span><bdi v-if="line.parts">{{ line.parts[1] }} <bdi class="number" dir="ltr">{{ line.parts[2] }}</bdi></bdi><bdi v-else>{{ line.name }}</bdi><small v-if="!line.live">{{ w.offline }}</small></span>
              <b>{{ error || (!data && !counts.length) ? '—' : line.total }}</b>
            </button>
          </div>
          <details>
            <summary class="ui-disclosure-summary"><CircleHelp :size="15" />{{ w.how }}</summary>
            <p v-for="kind in kinds" :key="kind">{{ w[`${kind}Hint`] }}</p>
            <p>{{ w.note }}</p>
          </details>
        </aside>
        <section ref="last" class="stream" :aria-label="w[filters.bucket]" :aria-busy="saving || loading">
          <div class="tools">
            <form class="lookup" role="search" @submit.prevent="filter({})">
              <Search :size="16" />
              <input :value="search" :disabled="saving" maxlength="80" autocomplete="off" :placeholder="w.search"
                :aria-label="w.search" @input="searchInput" @compositionend="searchInput" @keydown.esc="searchFor('')" />
              <button v-if="search" type="button" :disabled="saving" :aria-label="w.clear" @click="searchFor('')"><X :size="16" /></button>
            </form>
            <button type="button" class="tool" :aria-pressed="choosing" :disabled="!rows.length || saving" @click="toggleSelect">
              <CheckSquare :size="15" />{{ choosing ? w.cancel : w.choose }}
            </button>
          </div>
          <div class="kinds" role="group" :aria-label="w.all">
            <button type="button" :aria-pressed="!filters.kind" :disabled="saving" @click="filter({ kind: '' })">{{ w.all }}</button>
            <button v-for="kind in visibleKinds" :key="kind" type="button" :aria-pressed="filters.kind === kind"
              :disabled="saving" @click="filter({ kind })">{{ w[kind] }}
              <b v-if="counts.length">{{ countOf(counts, filters.bucket, filters.line_id, kind) }}</b>
            </button>
          </div>
          <div v-if="notice" class="notice" :class="{ warn: notice === 'stale' || notice === 'saveError' }" role="status">
            <span>{{ w[notice] }}</span>
            <button v-if="undo.length" type="button" :disabled="saving" @click="save('restore', undo)"><Undo2 :size="14"/>{{ w.undo }}</button>
            <button type="button" :aria-label="w.close" @click="clearNotice"><X :size="16" /></button>
          </div>
          <div v-if="choosing" class="batch">
            <label><input class="ui-check" type="checkbox" :checked="allChecked" :indeterminate="selected.length > 0 && !allChecked"
              :disabled="saving" :aria-label="w.selectPage" @change="selectPage" />{{ selected.length ? w.selected + ' ' + selected.length : w.selectPage }}</label>
            <button v-if="filters.bucket !== 'open'" type="button" :disabled="!selected.length || saving" @click="save('restore', selected)"><Undo2 :size="15" />{{ w.restore }}</button>
            <button v-if="filters.bucket !== 'done'" type="button" :disabled="!selected.length || saving" @click="schedule(selected)"><AlarmClock :size="15" />{{ w.defer }}</button>
            <button v-if="filters.bucket !== 'done'" type="button" :disabled="!selected.length || saving" @click="save('done', selected)"><Check :size="16" />{{ w.complete }}</button>
          </div>
          <div v-if="error" class="state" role="alert"><p>{{ w.error }}</p><button type="button" class="tool" @click="reload">{{ w.retry }}</button></div>
          <div v-else-if="!data" class="state" role="status">{{ w.loading }}</div>
          <div v-else-if="!rows.length" class="state">
            <CheckCheck :size="31" /><strong>{{ empty }}</strong>
            <p v-if="!hasFilter && filters.bucket === 'open'">{{ w.emptyHint }}</p>
            <button v-if="hasFilter" type="button" class="tool" @click="resetFilters">{{ w.reset }}</button>
          </div>
          <ul v-else>
            <FollowupRow v-for="item in rows" :key="itemKey(item)" :item="item" :bucket="filters.bucket"
              :choosing="choosing" :checked="checked.includes(itemKey(item))" :saving="saving"
              @select="toggle(item)" @done="save('done', [item])" @later="schedule([item])" @restore="save('restore', [item])" />
          </ul>
          <footer v-if="data">
            <span>{{ data.total }} {{ w.total(data.total) }} · {{ w.clock }} {{ stamp(data.now_ms) }}</span>
            <div v-if="pages > 1" class="pages">
              <button type="button" class="tool" :aria-label="w.previous" :disabled="saving || !data.page" @click="filter({ page:data.page - 1 })"><ChevronLeft :size="16" /></button>
              <span>{{ data.page + 1 }} / {{ pages }}</span>
              <button type="button" class="tool" :aria-label="w.next" :disabled="saving || data.page + 1 >= pages" @click="filter({ page:data.page + 1 })"><ChevronRight :size="16" /></button>
            </div>
          </footer>
        </section>
      </div>
      <ScheduleReminder v-if="scheduling.length" :count="scheduling.length" :now="now" :saving="saving"
        @close="scheduling = []" @save="due => save('later', scheduling, due)" />
    </template>
  </section>
</template>

<style src="./board.css" scoped></style>
