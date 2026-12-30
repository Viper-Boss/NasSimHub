<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { lineTagFallback } from '../utils/lineIdentity'
import { bootstrapResource } from '../state/workspace'
import { loadRules } from '../state/dialRules'
import { ruleCopy } from '../i18n/contactTools'

defineProps<{ issue:string; selected:string; rule:{ id:string; match:string }; blocked:boolean }>()
defineEmits<{confirm:[]}>()
const { locale } = useI18n()
const copy = computed(() => ruleCopy(locale.value))
function label(id:string) { return lineTagFallback(bootstrapResource.data?.lines.find(l => l.id === id),id) }
</script>
<template>
  <div v-if="issue || rule.match" class="route-choice" role="status">
    <span v-if="rule.match">{{ rule.match === 'contact' ? copy.contact : copy.prefix + rule.match }} · {{ label(rule.id) }}</span>
    <template v-if="blocked">
      <strong>{{ copy[issue as keyof typeof copy] }}</strong>
      <button v-if="issue==='error'" type="button" @click="loadRules()">{{ copy.retry }}</button>
      <button v-if="selected && issue!=='loading'" type="button" @click="$emit('confirm')">{{ copy.confirm }} {{ label(selected) }}</button>
    </template>
    <span v-else-if="issue">{{ copy.confirmed }}</span>
  </div>
</template>
<style scoped>
.route-choice{display:flex;align-items:center;flex-wrap:wrap;gap:.3rem .55rem;color:var(--text-muted);font-size:.77rem;line-height:1.5;overflow-wrap:anywhere}
.route-choice strong{color:var(--text);font-weight:550}
.route-choice button{font-size:inherit;font-weight:600;color:var(--accent-strong);background:var(--accent-soft);border-radius:8px;padding:.3rem .55rem;border:0;overflow-wrap:anywhere}
</style>
