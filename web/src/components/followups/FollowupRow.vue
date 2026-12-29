<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import {
  AlarmClock, ArrowUpRight, Check, Clock3, MailWarning, MessageSquareText, PhoneCall, PhoneMissed, PhoneOutgoing, Undo2
} from '@lucide/vue'
import { messageThreadRoute } from '../../router/messageRoute'
import { openDialer } from '../../state/ui'
import { displayPhoneNumber } from '../../state/workspace'
import { useWords } from './copy'
import { canReturnCall, describeLine, useStamp } from './presentation'
import type { Bucket, Item } from './model'

const props = defineProps<{ item: Item; bucket: Bucket; choosing: boolean; checked: boolean; saving: boolean }>()
const emit = defineEmits<{ select: []; done: []; later: []; restore: [] }>()
const w = useWords()
const router = useRouter()
const stamp = useStamp()
const icons = { message: MessageSquareText, missed: PhoneMissed, failed: MailWarning, call: PhoneCall }
const formatted = computed(() => props.item.peer && displayPhoneNumber(props.item.peer, props.item.line_id) || w.value.unknown)
const name = computed(() => props.item.contact.trim() || formatted.value)
const line = computed(() => describeLine(props.item.line_id, w.value.noLine))
const canDial = computed(() => canReturnCall(props.item))
const isCall = computed(() => props.item.kind === 'missed' || props.item.kind === 'call')
const action = computed(() => isCall.value ? w.value.detail : w.value.view)
const kindName = computed(() => {
  const { kind, unread, revision } = props.item
  if (kind !== 'message' || unread) return w.value[kind]
  return revision ? w.value.reminder : w.value.marked
})

function view() {
  const { kind, id, line_id, peer } = props.item
  if (props.choosing) emit('select')
  else if (isCall.value) void router.push({ name: 'calls', query: { selected: id, filter: kind === 'missed' ? 'missed' : undefined } })
  else void router.push(messageThreadRoute(line_id + '|' + peer, { focus: id }))
}
function draft() {
  const row = props.item
  if (canReturnCall(row)) openDialer(row.peer, row.contact, row.line_id)
}
</script>

<template>
  <li :class="['item', item.kind, { checked }]">
    <label v-if="choosing" class="pick">
      <input class="ui-check" type="checkbox" :aria-label="w.select + ' ' + name" :checked="checked" :disabled="saving" @change="emit('select')" />
    </label>
    <button type="button" class="record" :disabled="saving" :title="choosing ? w.select : action" @click="view">
      <span v-if="!choosing" class="glyph"><component :is="icons[item.kind]" :size="19" /></span>
      <span class="body">
        <span class="who"><strong><bdi>{{ name }}</bdi></strong>
          <bdi v-if="item.contact && name !== formatted" dir="ltr">{{ formatted }}</bdi>
          <ArrowUpRight v-if="!choosing" :size="13" /><span class="sr">{{ choosing ? w.select : action }}</span>
        </span>
        <span class="meta">
          <span class="kind">{{ kindName }}</span>
          <span v-if="item.kind === 'message' && item.unread" class="unread">{{ item.unread }} {{ w.unread }}</span>
          <time :title="new Date(item.timestamp_ms).toLocaleString()">{{ stamp(item.timestamp_ms) }}</time>
        </span>
        <span class="line"><i :style="{ background: line.color }"></i><bdi>{{ line.name }}</bdi><span v-if="!line.live">{{ w.offline }}</span></span>
        <span v-if="item.due_ms && bucket !== 'done'" class="due" :class="{ later: bucket === 'later' }">
          <AlarmClock :size="14" />{{ bucket === 'later' ? w.scheduled : w.due }} · {{ stamp(item.due_ms) }}
        </span>
      </span>
    </button>

    <div v-if="!choosing" class="actions">
      <button v-if="isCall" type="button" :disabled="saving || !canDial"
        :title="canDial ? w.draft : w.unavailable" class="original" @click="draft">
        <PhoneOutgoing :size="15" />{{ w.dial }}
      </button>
      <button v-else type="button" :disabled="saving" class="original" @click="view"><MessageSquareText :size="15" />{{ w.view }}</button>
      <button v-if="bucket !== 'done'" type="button" :disabled="saving" :title="w.schedule" @click="emit('later')">
        <Clock3 :size="15" />{{ bucket === 'later' ? w.edit : w.defer }}
      </button>
      <button v-if="bucket === 'later' || bucket === 'done'" type="button" :disabled="saving" @click="emit('restore')">
        <Undo2 :size="15" />{{ w.restore }}
      </button>
      <button v-if="bucket !== 'done'" class="finish" type="button" :disabled="saving" @click="emit('done')">
        <Check :size="16" />{{ w.complete }}
      </button>
    </div>
  </li>
</template>

<style scoped>
.item {display:flex;gap:8px;align-items:center;justify-content:space-between;border-top:1px solid var(--border);padding:14px 18px;--tint:var(--accent)}
.item.failed {--tint:var(--warning)}
.item.missed {--tint:var(--danger)}
.item.call {--tint:var(--success)}
.item.checked {background:var(--accent-soft)}
button {background:transparent;color:var(--text);border:0;cursor:pointer;font:inherit}
button:disabled {opacity:.52;cursor:default}
.sr {position:absolute;height:1px;width:1px;overflow:hidden;clip-path:inset(50%)}
.record {display:flex;gap:13px;text-align:start;align-items:flex-start;min-width:0;flex:1;padding:2px 0;border-radius:9px}
.record:hover strong {color:var(--accent)}
.glyph {display:grid;place-items:center;flex:none;width:38px;height:38px;margin-top:2px;border-radius:12px;color:var(--tint);background:color-mix(in srgb,var(--tint) 11%,transparent)}
.body {display:grid;gap:5px;min-width:0;font-size:12px;line-height:1.5;color:var(--muted);overflow-wrap:anywhere}
.who,.meta,.due,.line,.actions,.actions button {display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.who strong {color:var(--text);font-size:15px;font-weight:700;line-height:1.4}
.who>svg {color:var(--faint)}
.meta {font-variant-numeric:tabular-nums}
.kind {color:var(--tint);font-weight:600}
.line {color:var(--muted-strong,var(--muted));gap:6px}
.line bdi {min-width:0}
.line i {width:7px;height:7px;flex:none;border-radius:50%}
.line span {color:var(--muted)}
.due {gap:5px;color:var(--warning);font-weight:600}
.due.later {color:var(--accent)}
.pick {display:flex;align-items:center;align-self:stretch;padding:4px;cursor:pointer}
.actions {gap:5px;font-size:12px;max-width:50%;justify-content:flex-end}
.actions button {gap:5px;min-height:34px;padding:6px 9px;color:var(--muted-strong,var(--text));border-radius:9px;white-space:nowrap;font-weight:600}
.actions button:hover:enabled {background:var(--surface-hover);color:var(--text)}
.actions .finish {color:var(--success);background:color-mix(in srgb,var(--success) 10%,transparent)}
.actions .original {color:var(--accent)}
@container queue-list (max-width:665px) {
  .item {padding:14px;gap:9px;flex-wrap:wrap}
  .actions {margin-left:auto;max-width:100%;gap:3px}
  .record {flex-basis:85%;gap:10px}
  .actions button {font-size:12px;min-height:36px}
  .glyph {width:33px;height:33px}
}
@container queue-list (max-width:360px) {
  .item {padding:14px 11px}
  .actions button {padding-inline:7px}
  .who>svg {display:none}
}
</style>
