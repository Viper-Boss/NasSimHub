<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { BellRing, Send } from '@lucide/vue'
import { webPushLabels } from '../i18n/webPush'
import { fixtureMode } from '../api/client'
import {
  checkWebPush, repairWebPush,
  disableWebPush, enableWebPush, loadWebPush, setWebPushContent, testWebPush, webPushState as push
} from '../state/webPush'

const { locale } = useI18n()
const router = useRouter()
const t = computed(() => webPushLabels(locale.value))
// Reasons that pressing the button again cannot fix.
const blocked = computed(() => ['insecure', 'workerFailed', 'homeScreen', 'unsupported', 'denied'].includes(push.problem))
const good = computed(() => push.result === 'accepted')
loadWebPush()
</script>

<template>
  <section class="push">
    <header>
      <BellRing :size="20" />
      <div><h2>{{ t.heading }}</h2><p>{{ t.intro }}</p></div>
      <span :class="{ on: push.enabled }">{{ push.enabled ? t.on : t.off }}</span>
    </header>
    <label>
      <input type="checkbox" class="ui-check" :checked="push.content" :disabled="!!push.busy || (blocked && !push.enabled)"
        @change="setWebPushContent(($event.target as HTMLInputElement).checked)" />
      <span><strong>{{ t.content }}</strong><small>{{ t.contentHint }}</small></span>
    </label>
    <div class="push-actions">
      <button v-if="!push.enabled" type="button" class="primary-button" :disabled="!!push.busy || blocked" @click="enableWebPush(router)">
        {{ push.busy === 'enable' ? t.enabling : t.enable }}
      </button>
      <template v-else>
        <button type="button" class="secondary-button" :disabled="!!push.busy" @click="testWebPush">
          <Send :size="16" />{{ push.busy === 'test' ? t.testing : t.test }}
        </button>
        <button type="button" class="secondary-button" :disabled="!!push.busy" @click="disableWebPush">{{ t.disable }}</button>
      </template>
      <button v-if="!fixtureMode" type="button" class="secondary-button" :disabled="!!push.busy" @click="checkWebPush">
        {{push.busy==='check'?t.checking:t.check}}
      </button>
      <button v-if="push.enabled && !fixtureMode && (push.health==='mismatch'||push.health==='permission'||push.problem==='failed'||push.problem==='workerFailed')" type="button"
        class="secondary-button" :disabled="!!push.busy" @click="repairWebPush(router)">{{t.repair}}</button>
    </div>
    <p v-if="push.problem" role="alert" class="notice">{{ t[push.problem] }}</p>
    <p v-else-if="push.health" role="status" :class="push.health==='ready'?'good':'notice'">{{t[push.health]}}</p>
    <p v-else-if="push.result" role="status" :class="good ? 'good' : 'notice'">{{ t[push.result] }}</p>
    <ul><li v-for="note in t.notes" :key="note">{{ note }}</li></ul>
  </section>
</template>

<style scoped>
.push {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 14px;
  padding: clamp(14px, 2vw, 24px);
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--surface);
}
header { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 12px; align-items: start; }
header svg { color: var(--accent-strong); margin-top: 2px; }
header > span {
  padding: 3px 10px;
  border: 1px solid var(--border);
  border-radius: 99px;
  color: var(--muted);
  font-size: .78rem;
  white-space: nowrap;
}
header > .on { color: var(--success); border-color: currentColor; }
h2 { font-size: 1.05rem; line-height: 1.45; margin: 0; }
p, li, small { margin: 0; color: var(--muted); font-size: .84rem; line-height: 1.65; }
label { display: flex; gap: 10px; align-items: flex-start; cursor: pointer; }
label input { flex: none; margin-top: 3px; }
label strong { display: block; font-size: .92rem; font-weight: 600; }
.push-actions { display: flex; flex-wrap: wrap; gap: 10px; }
.push .notice { color: var(--warning); }
.push .good { color: var(--success); }
ul { display: grid; gap: 4px; margin: 0; padding: 14px 0 0 18px; border-top: 1px solid var(--border); }
</style>
