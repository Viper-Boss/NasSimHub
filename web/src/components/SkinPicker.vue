<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check } from '@lucide/vue'
import { setSkin, skin, type Skin } from '../state/appearance'
import { skins } from '../styles/skins/load'
import { skinCopy } from '../i18n/skinCopy'

const { locale } = useI18n()
const copy = computed(() => skinCopy(String(locale.value)))
const pending = ref<Skin | ''>('')
const failed = ref(false)
let generation = 0

async function choose(id: Skin): Promise<void> {
  const current = ++generation
  pending.value = id
  failed.value = false
  const shown = await setSkin(id)
  if (current !== generation) return
  pending.value = ''
  failed.value = !shown
}
</script>

<template>
  <section class="skin-picker" aria-labelledby="skin-picker-title">
    <h2 id="skin-picker-title">{{ copy.title }}</h2>
    <p>{{ copy.hint }}</p>
    <div class="skin-picker__options">
      <button v-for="id in skins" :key="id" type="button" class="skin-option" :aria-pressed="skin === id"
        :aria-busy="pending === id" @click="choose(id)">
        <span class="skin-option__preview" :class="'is-' + id" aria-hidden="true"><i /><i /><i /><i /></span>
        <span class="skin-option__name"><strong>{{ copy[id][0] }}</strong><Check v-if="skin === id" :size="17" aria-hidden="true" /></span>
        <small>{{ copy[id][1] }}</small>
      </button>
    </div>
    <p v-if="failed" class="field-error" role="alert">{{ copy.failed }}</p>
  </section>
</template>

<style scoped>
.skin-picker { container-type: inline-size; margin-bottom: 18px; }
h2 { font-size: 16px; font-weight: 650; }
p { margin: 4px 0 14px; color: var(--muted); font-size: 13px; line-height: 1.6; }
.skin-picker__options { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }
.skin-option { display: grid; gap: 4px; align-content: start; padding: 8px 8px 12px; color: var(--text); background: var(--surface); border: 2px solid var(--border); border-radius: var(--radius-control); text-align: start; cursor: pointer; }
.skin-option:hover { border-color: var(--border-strong); }
.skin-option[aria-pressed='true'] { border-color: var(--accent); }
.skin-option[aria-busy='true'] { opacity: .6; }
.skin-option__name { display: flex; align-items: center; justify-content: space-between; margin-top: 6px; padding-inline: 4px; font-size: 14px; }
.skin-option small { padding-inline: 4px; color: var(--muted); font-size: 12px; line-height: 1.5; }
/* The thumbnails are pictures of the skins, so their colours stay fixed. */
.skin-option__preview { position: relative; display: block; overflow: hidden; aspect-ratio: 16 / 10; border-radius: calc(var(--radius-control) * .6); }
.skin-option__preview i { position: absolute; display: block; }
.is-classic { background: #090f1c; }
.is-classic i { background: #101a2b; border: 1px solid #2a4060; border-radius: 3px; inset: 12% 52% 56% 24%; }
.is-classic i:nth-child(1) { inset: 0 82% 0 0; border-radius: 0; }
.is-classic i:nth-child(2) { inset: 12% 6% 56% 52%; background: #1a4d8f; }
.is-classic i:nth-child(4) { inset: 52% 6% 12% 24%; }
.is-cards { background: #fff; box-shadow: inset 0 0 0 1px #dfe2e8; }
.is-cards i { border-radius: 4px; inset: 14% 53% 48% 8%; background: #0a5cff; clip-path: polygon(0 0, 78% 0, 100% 34%, 100% 100%, 0 100%); }
.is-cards i:nth-child(2) { inset: 14% 8% 48% 53%; background: #ffb400; }
.is-cards i:nth-child(3) { inset: 62% 53% 14% 8%; background: #e9ebef; clip-path: none; }
.is-cards i:nth-child(4) { inset: 62% 8% 14% 53%; background: #12141a; clip-path: none; }
.is-night { background: #050d1f; }
.is-night i { height: 5%; background: #29446f; left: 10%; right: 10%; bottom: 12%; }
.is-night i:nth-child(1) { inset: -34% -14% auto auto; width: 62%; height: auto; aspect-ratio: 1; border-radius: 50%; background: radial-gradient(circle at 35% 65%, #0a2959 40%, #1f78d6 80%, #6fe3ff); }
.is-night i:nth-child(2) { left: 10%; right: 52%; bottom: 56%; height: 13%; background: #f2f7ff; }
.is-night i:nth-child(3) { bottom: 28%; }
.is-signal { background: linear-gradient(#ffd60a 62%, #fff 62%); box-shadow: inset 0 0 0 1px #ded9c4; }
.is-signal i { bottom: 32%; left: 10%; width: 14%; height: 40%; background: #111; }
.is-signal i:nth-child(2) { left: 28%; }
.is-signal i:nth-child(3) { left: 46%; }
.is-signal i:nth-child(4) { left: 64%; }
@container (max-width: 560px) { .skin-picker__options { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
