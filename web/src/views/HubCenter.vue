<script setup lang="ts">
import { computed,defineAsyncComponent,ref,watch,nextTick } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Network, ChartNoAxesCombined, PackageCheck, Stethoscope, Activity, Globe2, BookOpenText, AudioLines, Archive, LayoutGrid, Smartphone, ListChecks } from '@lucide/vue'
import { sessionState } from '../state/session'
import { hubTabs, centerLabel } from '../i18n/hubLabels'
const Quality=defineAsyncComponent(()=>import('../components/QualityPanel.vue'))
const Followups=defineAsyncComponent(()=>import('../components/followups/FollowupBoard.vue'))
const Fleet=defineAsyncComponent(()=>import('../components/FleetPanel.vue'))
const Health=defineAsyncComponent(()=>import('../components/HealthPanel.vue'))
const Upgrades=defineAsyncComponent(()=>import('../components/UpgradePanel.vue'))
const Assets=defineAsyncComponent(()=>import('../components/SimAssetCenter.vue'))
const Insights=defineAsyncComponent(()=>import('../components/CommunicationInsights.vue'))
const Console=defineAsyncComponent(()=>import('../components/HubConsole.vue'))
const Customize=defineAsyncComponent(()=>import('../components/HubPersonalize.vue'))
const Companion=defineAsyncComponent(()=>import('../components/CompanionPanel.vue'))
const route=useRoute()
const icons={operations:Activity,followups:ListChecks,quality:ChartNoAxesCombined,fleet:Network,health:Stethoscope,upgrades:PackageCheck,assets:Globe2,insights:BookOpenText,voice:AudioLines,backup:Archive,personal:LayoutGrid,companion:Smartphone}
const {locale}=useI18n()
const zh=computed(()=>locale.value.startsWith('zh'))
const tabs=computed(()=>(Object.keys(hubTabs) as (keyof typeof hubTabs)[]).filter(id=>sessionState.role==='admin'||['insights','companion','personal','quality','followups'].includes(id)))
const tab=computed(()=>tabs.value.find(id=>id===route.params.tab)??tabs.value[0]!)
const root=ref<HTMLElement>()
watch(tab,async()=>{await nextTick();if(root.value){root.value.scrollTop=0;root.value.querySelector('.chosen')?.scrollIntoView({block:'nearest',inline:'nearest'})}},{immediate:true})
</script>
<template>
  <div ref="root" class="hub-center">
    <main>
      <header><h1>{{ zh?centerLabel:'Control center' }}</h1></header>
      <nav><RouterLink v-for="id in tabs" :key="id" :to="'/center/'+id" :class="{chosen:tab===id}" :aria-current="tab===id?'page':undefined"><component :is="icons[id]" :size="16"/>{{ hubTabs[id][zh?0:1] }}</RouterLink></nav>
      <Quality v-if="tab==='quality'"/>
      <Followups v-else-if="tab==='followups'"/>
      <Fleet v-else-if="tab==='fleet'"/>
      <Health v-else-if="tab==='health'"/>
      <Upgrades v-else-if="tab==='upgrades'"/>
      <Assets v-else-if="tab==='assets'" />
      <Insights v-else-if="tab==='insights'" />
      <Customize v-else-if="tab==='personal'" />
      <Companion v-else-if="tab==='companion'" />
      <Console v-else :tab="tab" />
    </main>
  </div>
</template>
<style scoped>
.hub-center{height:100%;width:100%;overflow:auto;min-height:0;overscroll-behavior:contain;color:var(--text)}
main{width:min(100%,1250px);margin:auto;padding:clamp(16px,2.3vw,34px);box-sizing:border-box;min-width:0}
h1{font-size:24px;font-weight:720;margin:0 0 17px;letter-spacing:-.5px}
nav{display:flex;gap:5px;flex-wrap:wrap;margin:0 0 20px;padding:5px;background:var(--surface);border:1px solid var(--border);border-radius:15px}
nav a{color:var(--muted);padding:10px 12px;font-size:13px;font-weight:600;text-decoration:none;display:flex;align-items:center;gap:7px;white-space:nowrap;border-radius:10px}
nav a:hover{background:var(--surface-hover);color:var(--text)}
nav .chosen{background:var(--accent-soft);color:var(--accent);box-shadow:inset 0 0 0 1px var(--accent-border)}
main{container-type:inline-size}
@container (min-width:1150px){nav{gap:3px;justify-content:space-between}nav a{padding:10px 7px;gap:5px}}
@container (min-width:700px) and (max-width:1149px){nav{display:grid;grid-template-columns:repeat(6,minmax(0,1fr))}nav a{padding:10px 4px;justify-content:center;font-size:12px;white-space:normal;text-align:center}}
@media (min-width:861px){nav:has(> a:nth-child(12)):lang(en){display:grid;grid-template-columns:repeat(6,minmax(0,1fr))}nav:lang(en) a{white-space:normal;justify-content:center;text-align:center}}
@media(max-width:860px){h1{display:none}main{padding:12px 13px 88px}nav{display:flex;flex-wrap:nowrap;overflow-x:auto;scrollbar-width:none;margin:0 0 13px}nav a{padding:9px 11px}}
</style>
