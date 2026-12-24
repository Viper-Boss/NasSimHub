<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatSpace, type stickSpace } from './updateSpace'

const props = defineProps<{
  space: ReturnType<typeof stickSpace>
  hub: boolean
  installed: string
  candidate: boolean
}>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const unknown = computed(() => zh.value ? '未知' : 'Unknown')
const display = (bytes: number | null) => formatSpace(bytes, unknown.value)
const low = computed(() => props.space.low)
</script>

<template>
  <details class="space" :class="{low}">
    <summary>
      {{ zh ? '升级空间预览' : 'Storage preview' }} ·
      {{ hub ? (zh ? '数据卷可用' : 'Data volume free') : (zh ? '应用区可用' : 'App space free') }}
      <strong>{{ display(space.free) }}</strong>
      <span v-if="low" role="status">{{ zh ? '空间紧张' : 'Low space' }}</span>
    </summary>
    <dl>
      <div v-if="candidate">
        <dt>{{ zh ? '安装包大小' : 'Package size' }}</dt>
        <dd>{{ display(space.size) }}</dd>
      </div>
      <div v-if="!hub && candidate">
        <dt>{{ zh ? '扣除一份包后' : 'After one package' }}</dt>
        <dd>{{ display(space.margin) }}</dd>
      </div>
      <div>
        <dt>{{ zh ? '需保留当前版本' : 'Keep for fallback' }}</dt>
        <dd>{{ installed && installed !== '—' ? installed : unknown }}</dd>
      </div>
      <div>
        <dt>{{ zh ? '可回收空间' : 'Reclaimable' }}</dt>
        <dd>{{ unknown }}</dd>
      </div>
    </dl>
    <p v-if="hub">{{ zh ? '备份卷需超过 528 MiB，另需留出备份和解压空间。数据卷、备份卷和安装目录可能分开。' : 'Backups need over 528 MiB plus variable backup space. Data, backups and installation may use different volumes. Extraction size is unknown.' }}</p>
    <p v-else>{{ zh ? '仅按包大小估算，不含临时文件。应用区余量在 32 MiB 及以下时会告警。' : 'The estimate excludes temporary files. The app partition warns at 32 MiB or less.' }}</p>
    <p>{{ zh ? '未上报回退副本清单。请保留回退版本，预览不会清理文件。' : 'Rollback inventory is unavailable. Keep existing rollback copies. Preview deletes nothing.' }}</p>
  </details>
</template>

<style scoped>
.space { grid-column: 1 / -1; min-width: 0; padding: 9px 12px; border-radius: 10px; background: var(--surface-subtle); font-size: 13px; overflow-wrap: anywhere; font-variant-numeric: tabular-nums }
.space summary { cursor: pointer; color: var(--muted) }
.space strong { color: var(--text) }
.low summary, .low strong { color: light-dark(#a64613,#ffc281) }
.space span { margin-inline-start: 8px; font-weight: 650 }
.space dl { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,128px),1fr)); gap: 12px; margin-block: 12px }
.space dt { color: var(--muted); font-size: 12px }
.space dd { margin: 0; font-weight: 650 }
</style>
