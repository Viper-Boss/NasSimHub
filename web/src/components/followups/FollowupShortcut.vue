<script setup lang="ts">
import { defineAsyncComponent, ref, watch } from 'vue'
import { AlarmClock } from '@lucide/vue'
import { scope } from './api'
import { useWords } from './copy'

const props = defineProps<{ kind: 'message' | 'call'; sourceId: string }>()
const SourceReminder = defineAsyncComponent(() => import('./SourceReminder.vue'))
const w = useWords()
const open = ref(false)
watch([scope, () => props.sourceId, () => props.kind], () => { open.value = false }, { flush: 'sync' })
</script>

<template>
  <button v-if="scope" type="button" :class="kind === 'call' ? 'icon-button' : 'sms-remind'"
    :title="w.schedule" :aria-label="w.schedule" aria-haspopup="dialog" @click="open = true">
    <AlarmClock :size="kind === 'call' ? 18 : 15" />
  </button>
  <SourceReminder v-if="open && scope" :kind="kind" :source-id="sourceId" @close="open = false" />
</template>

<style scoped>
.sms-remind {display:inline-grid;place-items:center;vertical-align:middle;min-width:28px;min-height:28px;padding:0;margin-inline-start:3px;border:none;border-radius:8px;cursor:pointer;color:inherit;background:none}
.sms-remind:hover {background:color-mix(in srgb,currentColor 12%,transparent)}
</style>
