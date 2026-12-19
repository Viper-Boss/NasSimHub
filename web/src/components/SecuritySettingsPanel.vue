<script setup lang="ts">
import { ShieldCheck } from '@lucide/vue'
import { defineAsyncComponent, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { fixtureMode, gateway } from '../api/client'
import { securityPreviewHint } from '../i18n/securityPreview'
import type { AccountSession } from '../api/types'
import { showError, showSuccess } from '../state/feedback'
import { sessionState } from '../state/session'
import AccountSecurityForm from './AccountSecurityForm.vue'
import AccountSessionsPanel from './AccountSessionsPanel.vue'
import SettingsLoadBoundary from './settings/SettingsLoadBoundary.vue'

// The security centre (device trust, the security journal, link boundaries) is
// an administrator's tool with a good deal of its own copy. It loads as its own
// chunk, and only for an administrator: a member's security page stays the
// password form and the session list it always was, and requests nothing more.
const SecurityCentrePanel = defineAsyncComponent(() => import('./SecurityCentrePanel.vue'))

const { t, locale } = useI18n()
const sessions = ref<AccountSession[]>([])
const status = ref<'loading' | 'ready' | 'error'>('loading')
const loadError = ref('')
const revokingID = ref('')
const revokingOthers = ref(false)

async function loadSessions(): Promise<void> {
  status.value = 'loading'
  loadError.value = ''
  try {
    sessions.value = await gateway.listAccountSessions()
    status.value = 'ready'
  } catch (cause) {
    loadError.value =
      cause instanceof Error ? cause.message : t('account.sessionsLoadFailed')
    status.value = 'error'
  }
}

async function revokeSession(id: string): Promise<void> {
  if (revokingID.value || revokingOthers.value) return
  revokingID.value = id
  try {
    await gateway.logoutAccountSession(id)
    sessions.value = sessions.value.filter(session => session.id !== id)
    showSuccess(t('account.sessionLoggedOut'))
  } catch (cause) {
    showError(cause instanceof Error ? cause.message : t('account.sessionLogoutFailed'))
  } finally {
    revokingID.value = ''
  }
}

async function revokeOtherSessions(): Promise<void> {
  if (revokingID.value || revokingOthers.value) return
  revokingOthers.value = true
  try {
    await gateway.logoutOtherAccountSessions()
    sessions.value = sessions.value.filter(session => session.current)
    showSuccess(t('account.otherSessionsLoggedOut'))
  } catch (cause) {
    showError(cause instanceof Error ? cause.message : t('account.sessionLogoutFailed'))
    await loadSessions()
  } finally {
    revokingOthers.value = false
  }
}

onMounted(() => {
  void loadSessions()
})
</script>

<template>
  <SettingsLoadBoundary
    :loading="status === 'loading'"
    :error="status === 'error'"
    :loading-title="t('common.loading')"
    loading-shape="form"
    :error-title="t('account.sessionsLoadFailed')"
    :detail="loadError"
    retryable
    @retry="loadSessions"
  >
    <div class="security-settings-panel">
      <section class="security-identity" aria-labelledby="security-identity-title">
        <span class="security-identity__icon" aria-hidden="true">
          <ShieldCheck :size="20" />
        </span>
        <span class="security-identity__copy">
          <strong id="security-identity-title">{{ sessionState.username }}</strong>
          <small>
            {{
              sessionState.role === 'admin'
                ? t('account.administratorRole')
                : t('account.memberRole')
            }}
          </small>
        </span>
        <span class="security-identity__role">
          {{
            sessionState.role === 'admin'
              ? t('account.administrator')
              : t('account.member')
          }}
        </span>
      </section>

      <AccountSecurityForm />

      <AccountSessionsPanel
        :sessions="sessions"
        :revoking-session-id="revokingID"
        :revoking-others="revokingOthers"
        @revoke="revokeSession"
        @revoke-others="revokeOtherSessions"
      />

      <template v-if="!fixtureMode">
        <SecurityCentrePanel v-if="sessionState.role === 'admin'" />
      </template>
      <p v-else-if="sessionState.role === 'admin'" class="security-preview">{{ securityPreviewHint(locale) }}</p>
    </div>
  </SettingsLoadBoundary>
</template>

<style scoped>
.security-preview {
  margin: 0;
  padding-inline: 4px;
  color: var(--muted);
  font-size: .8125rem;
  line-height: 1.6;
}

.security-settings-panel {
  display: grid;
  width: 100%;
  max-width: var(--settings-preference-content-max);
  gap: 28px;
}

.security-identity {
  display: flex;
  max-width: var(--settings-preference-content-max);
  min-height: 66px;
  align-items: center;
  gap: 11px;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--border);
}

.security-identity__icon {
  display: inline-grid;
  width: 36px;
  height: 36px;
  flex: 0 0 36px;
  place-items: center;
  color: var(--accent-strong);
  background: var(--accent-soft);
  border-radius: 50%;
}

.security-identity__copy {
  display: flex;
  min-width: 0;
  flex: 1;
  flex-direction: column;
  gap: 3px;
}

.security-identity__copy strong {
  overflow: hidden;
  color: var(--text);
  font-size: 14px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.security-identity__copy small {
  color: var(--muted);
  font-size: 11px;
}

.security-identity__role {
  flex: 0 0 auto;
  padding: 5px 9px;
  color: var(--accent-strong);
  font-size: 11px;
  font-weight: 700;
  background: var(--accent-soft);
  border-radius: var(--radius-pill);
}
</style>
