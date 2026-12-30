<script setup lang="ts">
import { ListChecks } from '@lucide/vue'
import { scope, readQueue } from './api'
import { useFeed } from './useFeed'
import { useWords } from './copy'
import NoticeButton from '../daily/NoticeButton.vue'

const w = useWords()
const { data, error } = useFeed(readQueue, 90_000, { history: true })
</script>

<template>
  <NoticeButton />
  <RouterLink v-if="scope" class="secondary-button followup-link" to="/center/followups" :title="error ? w.error : w.title">
    <ListChecks :size="17" />{{ w.title }}
    <span v-if="data?.total" class="num">{{ data.total }}</span>
  </RouterLink>
</template>

<style scoped>
.followup-link {gap:7px}
.num {min-width:21px;padding:2px 5px;background:var(--accent);color:var(--background);font-size:12px;font-weight:800;line-height:17px;border-radius:20px;font-variant-numeric:tabular-nums}
</style>
