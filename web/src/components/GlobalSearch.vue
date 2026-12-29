<script setup lang="ts">
import { defineAsyncComponent, onBeforeUnmount, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search } from '@lucide/vue'
import { panel } from './daily/launch'
const { t } = useI18n()
const DailyPanel = defineAsyncComponent(() => import('./daily/DailyPanel.vue'))
function onShortcut(event: KeyboardEvent) {
  if (event.defaultPrevented || !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'k') return
  event.preventDefault()
  panel.value = 'search'
}
onMounted(() => document.addEventListener('keydown', onShortcut))
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onShortcut)
  panel.value = ''
})
</script>
<template>
  <div class="global-search">
    <button type="button" class="global-search__trigger" :aria-label="t('shell.globalSearch')" :title="t('shell.globalSearch')" aria-keyshortcuts="Control+K Meta+K" @click="panel='search'">
      <Search :size="18" aria-hidden="true" />
      <span>{{ t('shell.globalSearch') }}</span><kbd aria-hidden="true">Ctrl K</kbd>
    </button>
  </div>
  <DailyPanel v-if="panel" />
</template>
<style scoped>
.global-search {container-type:inline-size}
.global-search__trigger {display:flex;min-height:42px;width:100%;min-width:0;align-items:center;gap:9px;padding-inline:12px;border:1px solid var(--border);border-radius:var(--radius-md);color:var(--muted-strong);background:var(--surface-subtle);text-align:start}
.global-search__trigger span {overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.global-search__trigger kbd {margin-inline-start:auto;padding-inline:5px;border:1px solid var(--border);border-radius:5px;white-space:nowrap;font-size:.72rem}
@container (max-width:165px){.global-search__trigger kbd{display:none}}
@media(max-width:860px){.shell-header .global-search{display:block;width:42px;flex:0 0 42px}.global-search__trigger{display:grid;min-width:42px;justify-content:center;padding-inline:0}.global-search__trigger :is(span,kbd){display:none}}
</style>
