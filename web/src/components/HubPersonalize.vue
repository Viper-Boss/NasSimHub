<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUp,ArrowDown,House,EyeOff,ChartNoAxesCombined,RadioTower,MessagesSquare } from '@lucide/vue'
import { privateText,layoutCopy,quietCopy } from '../i18n/hubLabels'
import { localQuiet,homeGroups,hubLayout,setPrivacy } from '../state/hubLayout'
import {resetLayout,moveTile} from '../state/hubTileActions'
import SkinPicker from './SkinPicker.vue'
const {locale}=useI18n()
const q=computed(()=>quietCopy(locale.value))
const c=computed(()=>layoutCopy(locale.value))
const icons={metrics:RadioTower,stats:ChartNoAxesCombined,details:MessagesSquare}
const count=computed(()=>hubLayout.tiles.filter(t=>t.visible).length)
</script>
<template>
  <section class="layout-editor">
    <SkinPicker />
    <h2>{{c[0]}}</h2><p>{{c[1]}}</p>
    <div v-for="(tile,i) in hubLayout.tiles" :key="tile.id" class="tile">
      <strong><component :is="icons[tile.id]" :size="20"/>{{ c[2+homeGroups.indexOf(tile.id)] }}</strong>
      <label><input class="ui-check" v-model="tile.visible" :disabled="tile.visible && count===1" type="checkbox">{{ c[8] }}</label>
      <label><input class="ui-check" v-model="tile.expanded" :disabled="!tile.visible" type="checkbox">{{ c[7] }}</label>
      <button class="icon-button" :title="c[5]" :aria-label="c[5]" :disabled="i===0" @click="moveTile(i,-1)"><ArrowUp :size="16"/></button>
      <button class="icon-button" :title="c[6]" :aria-label="c[6]" :disabled="i===2" @click="moveTile(i,1)"><ArrowDown :size="16"/></button>
    </div>
    <p v-if="hubLayout.saveFailed" role="alert">{{c[10]}}</p>
    <section class="local-quiet">
      <label><input type="checkbox" v-model="localQuiet.enabled" class="ui-check"/><strong>{{q[0]}}</strong></label>
      <p>{{q[1]}}</p>
      <div v-if="localQuiet.enabled" class="hours">
        <label>{{q[2]}}<input type="number" min="0" max="23" v-model.number="localQuiet.from"/></label>
        <label>{{q[3]}}<input type="number" min="0" max="23" v-model.number="localQuiet.to"/></label>
        <p v-if="localQuiet.from===localQuiet.to || [localQuiet.from,localQuiet.to].some(h=>!Number.isInteger(h)||h<0||h>23)" role="alert">{{q[5]}}</p>
        <label>{{q[4]}}<textarea rows="2" v-model="localQuiet.vip" /></label>
      </div>
    </section>
    <footer><button class="secondary-button" @click="resetLayout">{{c[9]}}</button>
      <button class="secondary-button" @click="setPrivacy(true)"><EyeOff :size="16"/>{{privateText(locale)[0]}}</button>
      <RouterLink class="primary-button" to="/"><House :size="16"/>{{c[11]}}</RouterLink>
    </footer>
  </section>
</template>
<style scoped>
.layout-editor{background:var(--surface);padding:clamp(16px,2vw,28px);border:1px solid var(--border);border-radius:18px}
h2{font-size:19px}p{color:var(--muted);font-size:13px;margin:8px 0 24px}
.tile,footer,strong,label{display:flex;gap:12px;align-items:center;flex-wrap:wrap}
.tile{padding-block:16px;border-top:1px solid var(--border)}
strong{flex:1;min-width:180px;font-size:15px}strong svg{color:var(--accent)}
label{gap:6px;color:var(--muted);font-size:13px;cursor:pointer}
input{accent-color:var(--accent);width:17px;height:17px}footer{margin-top:16px}
@media(max-width:560px){strong{flex-basis:100%}.tile{gap:8px}footer{gap:6px}}
.local-quiet{border-block:1px solid var(--border);padding-block:18px}.local-quiet p{margin:8px 0 0}.hours{display:flex;align-items:center;flex-wrap:wrap;gap:15px;margin-top:14px}.hours input,.hours textarea{font:inherit;color:var(--text);background:var(--surface-subtle);border:1px solid var(--border);border-radius:9px;padding:8px;width:75px;height:auto}.hours label:last-child,.hours textarea{width:100%}
</style>
