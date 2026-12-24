<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CallSession, DeviceHardwareConfiguration, LineSummary } from '../api/types'
import { callMediaState } from '../state/callMedia'
import { quality } from '../state/quality'
import { voiceEvidence } from '../state/voiceEvidence'

const props=defineProps<{
  line: LineSummary
  hardware: DeviceHardwareConfiguration
  ims?: DeviceHardwareConfiguration['node_voice']
  session: CallSession | null
  bearer: string
}>()
const { locale }=useI18n()
const zh=computed(()=>locale.value.startsWith('zh'))
const now=ref(Date.now())
let timer:number|undefined
onMounted(()=>{ timer=window.setInterval(()=>{now.value=Date.now()},60000) })
onUnmounted(()=>window.clearInterval(timer))
const rows=computed(()=>voiceEvidence(props,{
  callID:callMediaState.callID, codec:quality.codec,
  active:quality.active&&callMediaState.status==='active'
},zh.value,now.value))
</script>

<template>
  <details class="voice-evidence">
    <summary class="ui-disclosure-summary">{{ zh?'VoLTE 通话诊断':'VoLTE diagnostics' }}</summary>
    <dl>
      <div v-for="[title,value,at] in rows" :key="title">
        <dt>{{ title }}</dt>
        <dd>{{ value }}<small v-if="at">{{ new Date(at).toLocaleString(locale) }}</small></dd>
      </div>
    </dl>
    <small>{{ zh?'LTE 驻网只表示数据接入制式。IMS 为最近 24 小时内的设备检测，实际承载以当前通话上报为准。浏览器编码仅适用于本机与网关之间。':'LTE access alone cannot verify VoLTE. IMS shows a device check from the last 24 hours. The bearer comes from the active call. The browser codec covers only the link to this gateway.' }}</small>
  </details>
</template>

<style scoped>
.voice-evidence{padding:12px 14px;border-radius:12px;border:1px solid var(--border);font-size:13px}
.voice-evidence dl{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(130px,100%),1fr));gap:12px;margin:14px 0}
.voice-evidence dt,.voice-evidence small{color:var(--muted);line-height:1.6}
.voice-evidence dd{margin:4px 0 0;font-weight:600;overflow-wrap:anywhere}
.voice-evidence dd small{display:block;font-weight:400}
</style>
