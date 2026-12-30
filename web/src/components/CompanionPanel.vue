<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { BadgeCheck, ChevronDown, ChevronRight, Download, MonitorSmartphone, QrCode, Server, Smartphone, UsersRound } from '@lucide/vue'
import { fixtureMode } from '../api/client'
import { companionLabels } from '../i18n/companion'
import { companion, installCompanion, registerOfflineNotice } from '../state/companion'
import { sessionState } from '../state/session'

const BackgroundPush = defineAsyncComponent(() => import('./BackgroundPush.vue'))
const IOSPairing = defineAsyncComponent(() => import('./PairingSettingsPanel.vue'))
const MobilePairing = defineAsyncComponent(() => import('./MobileEnrollmentPanel.vue'))
const { locale } = useI18n()
const t = computed(() => companionLabels(locale.value))
const secure = window.isSecureContext
onMounted(() => { if (!fixtureMode) void registerOfflineNotice() })
const installingAvailable = computed(() => secure && (!!companion.prompt || companion.busy))
const instructions = ref(false)
const mode = ref<'ios' | 'v1' | null>(null)
const pairable = computed(() => sessionState.status === 'authenticated' && sessionState.iosPairingEnabled)
watch([() => sessionState.userID, pairable], () => { mode.value = null })
const links = computed(() => [
  { icon: MonitorSmartphone, label: t.value.devices, description: t.value.devicesHint, path: '/settings/security' },
  ...(sessionState.role === 'admin' ? [{ icon: UsersRound, label: t.value.family, description: t.value.familyHint, path: '/settings/users' }] : []),
  { icon: Server, label: t.value.modules, description: t.value.modulesHint, path: '/devices' }
])
const options = computed(() => [
  { id: 'ios', label: t.value.native, description: t.value.nativeHint, icon: Smartphone },
  { id: 'v1', label: t.value.generic, description: t.value.genericHint, icon: QrCode }
] as const)
</script>

<template>
  <div class="companion">
    <section class="phone-app">
      <div class="phone-banner">
        <img :src="'/pwa-icon-192.png'" alt="" width="66" height="66" />
        <div class="phone-summary">
          <h2>{{ t.heading }}</h2>
          <p>{{ t.intro }}</p>
        </div>
        <div class="phone-controls">
          <span v-if="companion.installed"><BadgeCheck :size="17" />{{ t.installed }}</span>
          <button v-else-if="installingAvailable" type="button" class="primary-button" :disabled="companion.busy" @click="installCompanion">
            <Download :size="16" />{{ companion.busy ? t.installing : t.install }}
          </button>
          <button class="secondary-button" type="button" :aria-expanded="instructions" @click="instructions = !instructions">
            {{ installingAvailable || companion.installed ? t.steps : t.noPrompt }}<ChevronDown :size="15" :class="{ turned: instructions }" />
          </button>
        </div>
      </div>
      <p v-if="!secure" class="notice">{{ t.insecure }}</p>
      <p v-if="companion.accepted && !companion.installed" role="status">{{ t.accepted }}</p>
      <p v-if="companion.failed || companion.workerFailed" role="alert" class="notice">{{ companion.failed ? t.failed : t.workerFailed }}</p>
      <div v-if="instructions" class="phone-steps">
        <div><strong>iPhone / iPad</strong><p>{{ t.iosInstall }}</p></div>
        <div><strong>Android</strong><p>{{ t.androidInstall }}</p></div>
        <div><strong>Windows / macOS</strong><p>{{ t.desktopInstall }}</p></div>
      </div>
    </section>
    <BackgroundPush :key="sessionState.userID" />
    <nav class="phone-links">
      <RouterLink v-for="link in links" :key="link.path" :to="link.path">
        <component :is="link.icon" :size="20" />
        <div><strong>{{ link.label }}</strong><p>{{ link.description }}</p></div>
        <ChevronRight :size="15" />
      </RouterLink>
    </nav>
    <section class="phone-pair">
      <h2>{{ t.pairHeading }}</h2>
      <p v-if="!pairable">{{ t.denied }}</p>
      <p v-else-if="fixtureMode">{{ t.preview }}</p>
      <template v-else>
        <p v-if="!secure" class="notice">{{ t.unavailable }}</p>
        <p>{{ t.pairHint }}</p>
        <div class="phone-methods">
          <button v-for="option in options" :key="option.id" type="button" :aria-expanded="mode === option.id"
            @click="mode = mode === option.id ? null : option.id">
            <component :is="option.icon" :size="20" />
            <span><strong>{{ option.label }}</strong><span>{{ option.description }}</span></span>
            <ChevronDown :size="16" :class="{ turned: mode === option.id }" />
          </button>
        </div>
        <IOSPairing v-if="mode === 'ios'" :key="sessionState.userID" />
        <MobilePairing v-else-if="mode === 'v1'" :key="sessionState.userID" />
      </template>
    </section>
  </div>
</template>

<style scoped>
.companion {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  color: var(--text);
  container-type: inline-size;
}
.phone-app, .phone-pair {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  padding: clamp(14px, 2vw, 24px);
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--surface);
}
.phone-app { background: linear-gradient(115deg, var(--accent-soft), var(--surface) 80%); }
.phone-banner { display: grid; gap: 18px; align-items: center; grid-template-columns: auto 1fr auto; }
.phone-banner img { border-radius: 16px; }
.phone-controls { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.phone-controls span { display: inline-flex; color: var(--success); align-items: center; gap: 6px; font-size: .82rem; }
.phone-summary { display: grid; gap: 4px; }
.phone-app h2, .phone-pair h2 { font-size: 1.05rem; line-height: 1.45; margin: 0; }
.phone-app p, .phone-links p, .phone-pair > p, .phone-methods span span {
  display: block;
  margin: 0;
  color: var(--muted);
  font-size: .84rem;
  line-height: 1.65;
}
.phone-app .notice, .phone-pair .notice { color: var(--warning); }
.phone-links, .phone-methods, .phone-steps {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 260px), 1fr));
  gap: 12px;
}
.phone-steps { padding-top: 16px; margin-top: 4px; border-top: 1px solid var(--border); }
.phone-links a, .phone-methods button {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: start;
  padding: 16px;
  gap: 12px;
  text-align: start;
  color: var(--text);
  text-decoration: none;
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--surface);
}
.phone-methods button { background: var(--surface-subtle); }
.phone-links svg, .phone-methods svg { color: var(--accent-strong); }
.phone-links strong, .phone-methods strong, .phone-steps strong { display: block; margin-bottom: 5px; font-size: .92rem; }
.phone-links a:hover, .phone-methods button:hover, .phone-methods button[aria-expanded="true"] {
  border-color: var(--accent-border);
  background: var(--accent-soft);
}
.turned { transform: rotate(180deg); }
@container (max-width: 780px) {
  .phone-banner { grid-template-columns: auto minmax(0, 1fr); gap: 12px; align-items: start; }
  .phone-controls { grid-column: 1/-1; }
  .phone-banner img { width: 48px; height: 48px; border-radius: 12px; }
  .phone-links a, .phone-methods button { padding: 13px; }
}
</style>
