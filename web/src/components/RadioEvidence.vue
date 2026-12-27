<script setup lang="ts">
import { translations, labels } from '../i18n/radioEvidence'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { statusLabel, type Incident, type Layers, type SystemReport } from '../state/nodeStability'
const props = defineProps<{ layers: Layers; incidents?: Incident[]; health?: SystemReport }>()
const { locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const tr = (en: keyof typeof translations) => (zh.value ? translations[en] : en)
const label = (k: string) => labels[k]?.[zh.value ? 0 : 1] ?? statusLabel(k, zh.value)
const keys = ['management', 'sim', 'network', 'sms', 'voice', 'ims'] as const
const positive = ['ready', 'registered', 'volte', 'vowifi', 'online']
const hint = computed(() => {
  const l = props.layers
  if (l.failure_at) return tr('Could not verify services. Check') + ' · ' + label(l.failure_at)
  if (l.network !== 'registered') return tr('Waiting for registration to verify IMS.')
  if (l.bearer) return tr('Observed call bearer') + ' · ' + l.bearer.toUpperCase()
  switch (l.ims) {
    case 'volte':
    case 'vowifi':
      return tr('IMS voice service observed. Verify the bearer during a call.')
    case 'no_imsa':
      return tr('IMS interface missing. Voice registration is unknown.')
    case 'unregistered':
      return l.registration?.startsWith('roaming')
        ? tr('Roaming. Verify the carriers’ VoLTE roaming agreement.')
        : tr('Check voice provisioning and coverage.')
    case 'unavailable':
      return tr('IMS registered. Voice service or bearer is unconfirmed.')
    default:
      return tr('No recent IMS sample. LTE signal alone does not confirm VoLTE.')
  }
})
const boots = computed(() => [props.health?.radio_boot, props.health?.previous_radio_boot])
const clock = (at: string) => new Date(at).toLocaleString(locale.value, { hour12: false })
</script>

<template>
  <section class="evidence">
    <div class="stages">
      <div v-for="k in keys" :key="k">
        <small>{{ k === 'sim' ? 'SIM' : k === 'ims' ? 'IMS' : label(k) }}</small>
        <strong :class="{ ok: positive.includes(layers[k]) }">{{ label(layers[k]) }}</strong>
      </div>
    </div>
    <p>{{ hint }}</p>
    <p v-if="layers.network === 'registered'">
      <span v-if="layers.registration"
        >{{ layers.registration.startsWith('roaming') ? tr('Roaming') : tr('Home network') }} ·
      </span>
      {{ tr('Data roaming on device') }} ·
      <strong v-if="layers.data_roaming_policy === 'allowed'" class="roaming-cost">{{
        tr('Allowed, charges may apply')
      }}</strong>
      <span v-else>{{
        layers.data_roaming_policy === 'home_only' ? tr('Home network only') : tr('Not verified')
      }}</span>
    </p>
    <p v-if="layers.score != null">
      <b>{{ tr('Health') }} {{ layers.score }} / 100</b>
      <span v-for="d in layers.deductions" :key="d.code"> · {{ label(d.code) }} −{{ d.points }}</span>
    </p>
    <details v-if="layers.timeline?.length">
      <summary class="ui-disclosure-summary">{{ tr('Boot timeline · first observations') }}</summary>
      <ol>
        <li v-for="step in layers.timeline" :key="step.name">
          <b>+{{ step.seconds }} s</b> {{ label(step.name) }}
        </li>
      </ol>
    </details>
    <template v-for="(r, i) in boots" :key="i">
      <p v-if="r?.resets != null">
        {{ i ? tr('Previous boot') : tr('This boot') }} · {{ tr('Observed resets') }} {{ r.resets }}
        <template v-if="r.last != null">
          · +{{ r.last }} s {{ label(r.reason) }} ·
          {{
            r.recovery != null ? label('recovered') + ' ' + r.recovery + ' s' : tr('Recovery unverified')
          }}</template
        >
      </p>
    </template>
    <details v-if="incidents?.length">
      <summary class="ui-disclosure-summary">{{ tr('Recent changes') }} · {{ incidents.length }}</summary>
      <ol class="log">
        <li v-for="(e, i) in incidents.slice().reverse()" :key="i">
          <time :datetime="e.at">{{ clock(e.at) }}</time>
          <span
            >{{ label(e.stage) }} · {{ e.reason ? label(e.reason) : label(e.network) }}
            {{ e.ims === 'unknown' ? '' : label(e.ims) }}</span
          >
          <small v-if="e.uptime"
            >+{{ e.uptime }} s {{ e.signal != null ? ' · ' + e.signal + '%' : '' }}
            {{ e.temp != null ? ' · ' + e.temp + '°C' : '' }}</small
          >
        </li>
      </ol>
    </details>
  </section>
</template>

<style scoped>
.roaming-cost {
  color: var(--warning, #d99025);
}
.evidence {
  container-type: inline-size;
  margin-block: 0.8rem;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.stages {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.4rem;
}
@container (min-width: 19rem) {
  .stages {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
@container (min-width: 40rem) {
  .stages {
    grid-template-columns: repeat(6, minmax(0, 1fr));
  }
}
.stages div {
  padding: 0.5rem clamp(0.35rem, 2cqi, 0.6rem);
  background: color-mix(in srgb, currentColor 5%, transparent);
  border-radius: 0.65rem;
}
strong,
small {
  display: block;
}
small,
time {
  opacity: 0.76;
}
.ok {
  color: var(--success, currentColor);
}
p {
  margin: 0.45rem 0;
}
summary {
  cursor: pointer;
  font-weight: 600;
  padding: 0.35rem 0;
}
ol {
  padding: 0;
  margin: 0.4rem;
  list-style: none;
  font-variant-numeric: tabular-nums;
}
li {
  padding: 0.2rem 0.75rem;
  border-inline-start: 2px solid var(--accent, currentColor);
}
li b {
  display: inline-block;
  min-width: 5rem;
}
.log {
  max-height: 15rem;
  overflow: auto;
}
.log li {
  display: flex;
  flex-wrap: wrap;
  gap: 0.3rem 1rem;
  padding: 0.45rem 0.75rem;
}
.log li:nth-child(odd) {
  background: color-mix(in srgb, currentColor 3%, transparent);
}
</style>
