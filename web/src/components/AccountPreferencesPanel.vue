<script setup lang="ts">
import AccountSettingsPanel from './AccountSettingsPanel.vue'
import SkinPicker from './SkinPicker.vue'
import { computed } from 'vue'
import { Sun, Moon, Monitor, Eclipse, Check } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { displayCopy } from '../i18n/displayCopy'
import { displayMode, accent, accents, reduceMotion, setMode, setAccent, setReduceMotion } from '../state/appearance'
const { locale } = useI18n()
const modes = { system: Monitor, light: Sun, dark: Moon, oled: Eclipse }
const previews = { default: 'var(--accent)', ocean: '#318aff', jade: '#17ae8d', violet: '#9960fa', rose: '#e83f7e' }
const copy = computed(() => displayCopy(locale.value))
</script>

<template>
  <SkinPicker />
  <section class="display-panel" aria-labelledby="display-title">
    <h2 id="display-title">{{ copy.title }}</h2>
    <p>{{ copy.local }}</p>
    <div class="display-modes" role="group" :aria-label="copy.title">
      <button v-for="(icon, key) in modes" :key="key" type="button" :aria-pressed="displayMode === key" @click="setMode(key)">
        <component :is="icon" :size="17" aria-hidden="true" />{{ copy[key] }}
      </button>
    </div>
    <div class="display-colors" role="group" :aria-label="copy.color">
      <strong>{{ copy.color }} <small>{{ copy[accent] }}</small></strong>
      <button v-for="key in accents" :key="key" type="button" :title="copy[key]" :aria-label="copy[key]"
        :aria-pressed="accent === key" @click="setAccent(key)">
        <span :style="{ background: previews[key] }" :class="{ default: key === 'default' }">
          <Check v-if="key === accent" :size="17" :stroke-width="3" aria-hidden="true" />
        </span>
      </button>
    </div>
    <button class="motion-toggle" type="button" role="switch" :aria-checked="reduceMotion" @click="setReduceMotion(!reduceMotion)">
      <span><strong>{{ copy.reduce }}</strong><small>{{ copy.hint }}</small></span>
      <span class="toggle-track" aria-hidden="true" />
    </button>
  </section>
  <AccountSettingsPanel :show-identity="false" />
</template>

<style scoped>
.display-panel { container-type: inline-size; padding: clamp(12px, 3cqi, 22px); margin-bottom: 16px; border: 1px solid var(--border); border-radius: 14px; background: var(--surface); }
h2 { margin: 0; font-size: 16px; }
p, small { color: var(--muted); font-size: 13px; font-weight: 400; line-height: 1.6; }
p { margin: 4px 0 14px; }
strong { font-size: 14px; }
button { color: var(--text); cursor: pointer; background: transparent; min-height: 44px; padding: 0; }
button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.display-modes { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); gap: 6px; }
.display-modes button { display: flex; gap: 6px; align-items: center; justify-content: center; padding: 4px; font-size: .83rem; background: var(--surface-subtle); border: 1px solid var(--border); border-radius: var(--radius-control); }
.display-modes button[aria-pressed=true] { color: var(--accent-strong); background: var(--accent-soft); border-color: var(--accent); }
.display-colors { display: flex; flex-wrap: wrap; align-items: center; margin-block: 12px; }
.display-colors strong { margin-inline-end: auto; }
.display-colors small { margin-inline-start: 6px; }
.display-colors button { display: grid; place-items: center; width: 44px; border-radius: 50%; }
.display-colors span { display: grid; place-items: center; width: 28px; height: 28px; border-radius: 50%; color: #fff; }
.display-colors span.default { color: var(--on-accent); }
.display-colors button[aria-pressed=true] span { outline: 2px solid var(--text); outline-offset: 3px; }
.motion-toggle { width: 100%; display: flex; justify-content: space-between; align-items: center; gap: 16px; text-align: start; border-top: 1px solid var(--border); padding-top: 14px; }
.motion-toggle small { display: block; margin-top: 4px; }
.toggle-track { flex: none; width: 40px; height: 24px; border-radius: 20px; background: var(--muted); padding: 4px; }
.toggle-track::after { content: ''; display: block; border-radius: 50%; width: 16px; height: 16px; background: var(--surface); }
[aria-checked=true] .toggle-track { background: var(--accent); }
[aria-checked=true] .toggle-track::after { margin-inline-start: auto; background: var(--on-accent); }
@container (max-width: 424px) {
  .display-modes { grid-template-columns: repeat(2,minmax(0,1fr)); }
  .display-colors strong { width: 100%; }
}
</style>
