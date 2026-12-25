import { createApp } from 'vue'
import App from './App.vue'
import { i18n } from './i18n'
import { ensureSession } from './state/session'
import {
  checkForApplicationUpdate,
  installStaleAssetRecovery
} from './state/staleAssetRecovery'
import './style.css'
import './styles/homesim.css'
import './styles/redesign.css'
import { initializeAppearance } from './state/appearance'
import { initializeCompanion } from './state/companion'

const appearanceReady = initializeAppearance()

if (!import.meta.env.DEV) installStaleAssetRecovery()

async function mount(): Promise<void> {
  if (!import.meta.env.DEV) await checkForApplicationUpdate()
  const { default: router } = await import('./router')
  await ensureSession()
  await appearanceReady
  createApp(App).use(i18n).use(router).mount('#app')
}

initializeCompanion()
void mount()
