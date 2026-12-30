<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { ArrowRight, Eye, EyeOff, Globe2, LoaderCircle, LockKeyhole, ShieldCheck, UserRound, UserRoundPlus } from '@lucide/vue'
import { gateway } from '../api/client'
import SelectControl from '../components/SelectControl.vue'
import SignalPlanet from '../components/SignalPlanet.vue'
import { entryLabels } from '../i18n/entry'
import { setSystemLanguage, type ResolvedLocale } from '../i18n'
import AppearanceToggle from '../components/AppearanceToggle.vue'
import { login, sessionState, setup as setupAdministrator } from '../state/session'
import {
  minimumPasswordCharacters,
  passwordCharacterCount
} from '../utils/password'

const route = useRoute()
const router = useRouter()
const { t, locale } = useI18n()
const copy = computed(() => entryLabels(locale.value))
const languages = computed(() =>
  ['zh-CN','zh-TW','en-US','ja-JP','vi-VN','de-DE','fr-FR','es-ES','pt-BR'].map(value => ({
    value, label: t('language.' + value.replace('-', ''))
  }))
)
const confirmVisible = ref(false)
async function selectLanguage(value: string) {
  try {
    await setSystemLanguage(value as ResolvedLocale)
    submitError.value = ''
  } catch {
    submitError.value = t('settings.languageSaveFailed')
  }
}
const username = ref('')
const password = ref('')
const reveal = ref(false)
const confirmation = ref('')
const submitting = ref(false)
const submitError = ref('')
const isSetup = computed(() => sessionState.setupRequired)

// A data directory that was created on another machine.
//
// Shown INSTEAD of the login and setup forms, not beside them: on a cloned
// gateway the inherited password is refused and setup is refused, so offering
// either would be offering a control that cannot work.
const needsProvisioning = computed(() => sessionState.provisionRequired)
const machineID = ref('')
const previousMachineID = ref('')
const divergingSources = ref<string[]>([])
const confirmMachineID = ref('')
const resetToken = ref('')
const resetting = ref(false)
const resetDone = ref(false)

onMounted(async () => {
  if (!needsProvisioning.value) return
  try {
    const status = await gateway.provisionStatus()
    machineID.value = status.machine_id
    previousMachineID.value = status.previous_machine_id || ''
    divergingSources.value = status.diverging_sources || []
  } catch {
    // Leaving the identifier blank is honest: the operator cannot confirm a
    // value the gateway would not tell us, and the reset refuses a wrong one.
  }
})

const canReset = computed(
  () => machineID.value !== '' && confirmMachineID.value.trim() === machineID.value && /^[a-f0-9]{64}$/i.test(resetToken.value.trim())
)

async function requestReset(): Promise<void> {
  if (!canReset.value || resetting.value) return
  resetting.value = true
  submitError.value = ''
  try {
    await gateway.requestProvisionReset(confirmMachineID.value.trim(), resetToken.value.trim())
    resetToken.value = ''
    resetDone.value = true
  } catch (error) {
    submitError.value = error instanceof Error ? error.message : t('auth.provision.failed')
  } finally {
    resetting.value = false
  }
}
const visibleError = computed(() => submitError.value || sessionState.error)
const visibleNotice = computed(() =>
  !isSetup.value && route.query.passwordChanged === '1' && !visibleError.value
    ? t('auth.passwordChanged')
    : ''
)

function destination(): string {
  const redirect = route.query.redirect
  if (
    typeof redirect === 'string' &&
    redirect.startsWith('/') &&
    !redirect.startsWith('//') &&
    redirect !== '/login'
  ) {
    return redirect
  }
  return '/'
}

async function submit(): Promise<void> {
  if (submitting.value) return
  const normalizedUsername = username.value.trim()
  if (!normalizedUsername || !password.value) {
    submitError.value = isSetup.value
      ? t('auth.enterSetupCredentials')
      : t('auth.enterCredentials')
    return
  }
  if (
    isSetup.value &&
    passwordCharacterCount(password.value) < minimumPasswordCharacters
  ) {
    submitError.value = t('auth.setupPasswordTooShort', {
      count: minimumPasswordCharacters
    })
    return
  }
  if (isSetup.value && password.value !== confirmation.value) {
    submitError.value = t('auth.passwordMismatch')
    return
  }

  const firstRun = isSetup.value
  submitting.value = true
  submitError.value = ''
  try {
    if (isSetup.value) {
      await setupAdministrator(normalizedUsername, password.value)
    } else {
      await login(normalizedUsername, password.value)
    }
    if (firstRun && destination() === '/') await router.replace({ path: '/settings', query: { guide: '1' } })
    else await router.replace(destination())
  } catch (error) {
    submitError.value =
      error instanceof Error
        ? error.message
        : isSetup.value
          ? t('auth.setupFailed')
          : t('auth.loginFailed')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <main class="entry">
    <div class="entry-inner">
      <header class="entry-bar">
        <div class="wordmark"><img src="/favicon.svg" width="40" height="40" alt="" />NasSimHub</div>
        <div class="entry-tools">
          <div class="language">
            <Globe2 :size="17" aria-hidden="true" />
            <SelectControl :label="t('settings.systemLanguage')" :model-value="locale"
              :options="languages" compact @change="selectLanguage" />
          </div>
          <AppearanceToggle />
        </div>
      </header>
      <div class="stage" :class="{ recovery: needsProvisioning }">
        <aside v-if="!needsProvisioning" class="welcome">
          <h2>{{ copy.first }}<em>{{ copy.second }}</em></h2>
          <p>{{ copy.intro }}</p>
          <SignalPlanet />
        </aside>
        <section class="access" aria-labelledby="login-title">
      <template v-if="needsProvisioning">
        <header>
          <h1 id="login-title">{{ t('auth.provision.title') }}</h1>
          <p>{{ sessionState.provisionReason || t('auth.provision.body') }}</p>
        </header>

        <aside class="provision-notice" role="alert">
          <p>{{ t('auth.provision.consequences') }}</p>
          <dl v-if="machineID" class="provision-facts">
            <div>
              <dt>{{ t('auth.provision.thisMachine') }}</dt>
              <dd>{{ machineID }}</dd>
            </div>
            <div v-if="previousMachineID">
              <dt>{{ t('auth.provision.previousMachine') }}</dt>
              <dd>{{ previousMachineID }}</dd>
            </div>
            <div v-if="divergingSources.length">
              <dt>{{ t('auth.provision.changed') }}</dt>
              <dd>{{ divergingSources.join(', ') }}</dd>
            </div>
          </dl>
        </aside>

        <p v-if="resetDone" class="provision-done" role="status">
          {{ t('auth.provision.pending') }}
        </p>

        <form v-else class="login-form" @submit.prevent="requestReset">
          <label class="field">
            <span>{{ t('serviceErrors.localResetCode') }}</span>
            <input v-model="resetToken" name="reset-token" type="password" autocomplete="off" :disabled="resetting" />
            <small>{{ t('serviceErrors.localResetHint') }}</small>
          </label>
          <label class="field">
            <span>{{ t('auth.provision.confirmLabel') }}</span>
            <input
              v-model="confirmMachineID"
              name="confirm-machine-id"
              type="text"
              autocomplete="off"
              autocapitalize="none"
              spellcheck="false"
              :placeholder="machineID"
              :disabled="resetting"
            />
          </label>
          <p v-if="visibleError" class="login-error" role="alert">{{ visibleError }}</p>
          <button type="submit" class="danger" :disabled="!canReset || resetting">
            <LoaderCircle v-if="resetting" class="spin" :size="18" />
            <span>{{ t('auth.provision.action') }}</span>
          </button>
        </form>
      </template>

      <template v-else>
        <header class="form-title">
          <span class="signet">
            <UserRoundPlus v-if="isSetup" :size="24" />
            <LockKeyhole v-else :size="23" />
          </span>
          <h1 id="login-title">{{ isSetup ? t('auth.quickStart') : copy.welcome }}</h1>
          <p>{{ isSetup ? t('auth.quickStartDescription') : copy.subtitle }}</p>
        </header>
        <form class="credentials" @submit.prevent="submit">
          <div class="row">
            <label for="account-username">{{ t('auth.username') }}</label>
            <div class="control">
              <UserRound :size="18" aria-hidden="true" />
              <input id="account-username" v-model="username" name="username" type="text"
                autocomplete="username" autocapitalize="none" spellcheck="false"
                :placeholder="copy.user" :disabled="submitting" />
            </div>
          </div>
          <div class="row">
            <label for="account-password">{{ t('auth.password') }}</label>
            <div class="control">
              <LockKeyhole :size="18" aria-hidden="true" />
              <input id="account-password" v-model="password" name="password"
                :type="reveal ? 'text' : 'password'"
                :placeholder="isSetup ? copy.minimum.replace('{n}', String(minimumPasswordCharacters)) : copy.pass"
                :autocomplete="isSetup ? 'new-password' : 'current-password'" :disabled="submitting" />
              <button type="button" :aria-label="t(reveal ? 'account.hidePassword' : 'account.showPassword')"
                :aria-pressed="reveal" aria-controls="account-password" @click="reveal = !reveal">
                <EyeOff v-if="reveal" :size="18" /><Eye v-else :size="18" />
              </button>
            </div>
          </div>
          <div v-if="isSetup" class="row">
            <label for="confirm-password">{{ t('auth.confirmPassword') }}</label>
            <div class="control">
              <LockKeyhole :size="18" aria-hidden="true" />
              <input id="confirm-password" v-model="confirmation" name="password-confirmation"
                :type="confirmVisible ? 'text' : 'password'" :placeholder="copy.repeat"
                autocomplete="new-password" :disabled="submitting" />
              <button type="button" :aria-label="t(confirmVisible ? 'account.hidePassword' : 'account.showPassword')"
                :aria-pressed="confirmVisible" aria-controls="confirm-password" @click="confirmVisible = !confirmVisible">
                <EyeOff v-if="confirmVisible" :size="18" /><Eye v-else :size="18" />
              </button>
            </div>
          </div>
          <p v-if="visibleError" class="login-error" role="alert">{{ visibleError }}</p>
          <p v-else-if="visibleNotice" class="login-notice" role="status">{{ visibleNotice }}</p>
          <button class="enter" type="submit" :disabled="submitting">
            {{ submitting
              ? isSetup ? t('auth.settingUp') : t('auth.loggingIn')
              : isSetup ? t('auth.completeSetup') : t('auth.login') }}
            <LoaderCircle v-if="submitting" class="spin" :size="18" />
            <ArrowRight v-else :size="19" />
          </button>
        </form>
        <aside class="footnote" :class="{ guard: isSetup }" role="note">
          <ShieldCheck :size="16" aria-hidden="true" />
          <span>{{ isSetup ? copy.guard : copy.privacy }}</span>
        </aside>
      </template>
        </section>
      </div>
    </div>
  </main>
</template>

<style scoped src="./entry.css"></style>
