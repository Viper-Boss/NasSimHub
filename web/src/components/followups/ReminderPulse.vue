<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { BellRing, X } from '@lucide/vue'
import { readClock, scope } from './api'
import { useFeed } from './useFeed'
import { useWords } from './copy'

const props = defineProps<{ muted: boolean }>()
const w = useWords()
const route = useRoute()
const dismissed = ref(0)
watch(scope, () => { dismissed.value = 0 }, { flush: 'sync' })
const { data, clear } = useFeed(readClock, 150_000, {
  paused: () => props.muted || route.path === '/center/followups'
})
watch(() => props.muted || route.path === '/center/followups', paused => {
  if (paused) clear()
}, { flush: 'sync' })
</script>

<template>
  <aside v-if="!muted && data && data.due_count > 0 && data.latest_ms > dismissed && route.path !== '/center/followups'"
    class="reminder-pulse" role="status" aria-live="polite">
    <BellRing :size="19" />
    <span>{{ data.due_count }} {{ w.notice(data.due_count) }}</span>
    <RouterLink to="/center/followups" @click="dismissed = data.latest_ms">{{ w.jump }}</RouterLink>
    <button type="button" :aria-label="w.close" @click="dismissed = data.latest_ms"><X :size="17" /></button>
  </aside>
</template>

<style scoped>
.reminder-pulse {display:flex;gap:10px;align-items:center;position:fixed;bottom:24px;right:24px;z-index:60;max-width:calc(100vw - 28px);padding:10px 10px 10px 16px;border:1px solid var(--accent-border);border-radius:15px;box-shadow:0 9px 32px #06163130;background:var(--surface);color:var(--text);font-size:14px;font-weight:600}
.reminder-pulse > svg {color:var(--accent);flex:none}
a {margin-left:auto;color:var(--accent);text-decoration:none;white-space:nowrap;padding:7px}
a:hover {text-decoration:underline}
button {display:grid;flex:none;place-items:center;background:transparent;color:var(--muted);border:0;width:34px;height:34px;border-radius:10px;cursor:pointer}
button:hover {background:var(--surface-hover);color:var(--text)}
@media(max-width:860px){.reminder-pulse{bottom:calc(84px + env(safe-area-inset-bottom));right:14px;gap:6px;font-size:13px}}
</style>
