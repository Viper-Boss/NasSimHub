<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Bell,
  CardSim,
  KeyRound,
  LoaderCircle,
  MessageSquareText,
  PhoneMissed,
  Save,
  Send,
  Trash2,
  UsersRound,
  X
} from '@lucide/vue'
import type { LineSummary, TelegramUnit, UserAccount } from '../api/types'
import { ApiError } from '../api/types'
import { fixtureMode, gateway } from '../api/client'
import { useInitialLoadBarrier } from '../composables/useInitialLoadBarrier'
import { showError, showSuccess } from '../state/feedback'
import { sessionState } from '../state/session'
import {
  bootstrapResource,
  deleteTelegramUnit,
  lineKey,
  lineLabel,
  loadBootstrap,
  saveTelegramUnit
} from '../state/workspace'
import SelectControl from './SelectControl.vue'
import SettingsLineScopeList from './settings/SettingsLineScopeList.vue'
import SettingsLoadBoundary from './settings/SettingsLoadBoundary.vue'

type TelegramScopeOption = {
  id: string
  label: string
  phoneNumber: string
  line?: LineSummary
}

const { t } = useI18n()
const props = defineProps<{ unit?: TelegramUnit }>()
const emit = defineEmits<{ close: []; busy: [value: boolean] }>()
const selectedUnit = props.unit
const creating = !selectedUnit
const displayName = ref('')
const enabled = ref(true)
const chatID = ref('')
const adminID = ref('')
const assignedUserID = ref('')
const allLines = ref(true)
const lineScopes = ref<string[]>([])
const incomingSMS = ref(true)
const missedCalls = ref(true)
const botToken = ref('')
const saving = ref(false)
const deleting = ref(false)
watch(() => saving.value || deleting.value, value => emit('busy', value), { flush: 'sync' })
const deleteConfirm = ref(false)
const saveError = ref('')
const loadError = ref('')
const users = ref<UserAccount[]>([])
const { loading: initialLoading, waitFor: waitForInitialLoad } = useInitialLoadBarrier()
const isAdmin = computed(() => sessionState.role === 'admin')
const currentSessionUser = computed<UserAccount>(() => ({
  id: sessionState.userID,
  username: sessionState.username,
  role: sessionState.role === 'admin' ? 'admin' : 'member',
  enabled: true,
  ios_pairing_enabled: sessionState.iosPairingEnabled,
  ios_pairing_has_credential: false,
  ios_pairing_paired: false,
  ios_pairing_device_count: 0,
  ios_pairing_pending: false,
  revision: 0,
  line_ids: [...sessionState.allowedLineIDs],
  created_at: '',
  updated_at: ''
}))
const availableUsers = computed(() =>
  isAdmin.value ? users.value : [currentSessionUser.value]
)
const assignedUserOptions = computed(() =>
  availableUsers.value.map(user => ({
    value: user.id,
    label: user.username,
    description: user.enabled ? '' : t('users.disabled')
  }))
)

const lines = computed(
  () => bootstrapResource.data?.line_catalog || bootstrapResource.data?.lines || []
)
const assignedUser = computed(() =>
  availableUsers.value.find(user => user.id === assignedUserID.value)
)
const inheritedLineIDs = computed(() => {
  if (!assignedUser.value) return []
  return assignedUser.value.line_ids
})

const scopeOptions = computed<TelegramScopeOption[]>(() => {
  const inherited = new Set(inheritedLineIDs.value)
  const options: TelegramScopeOption[] = lines.value.flatMap(line => {
    const id = lineKey(line)
    return id && inherited.has(id)
      ? [{
          id,
          label: lineLabel(line),
          phoneNumber: line.phone_number.trim(),
          line
        }]
      : []
  })
  for (const scope of lineScopes.value) {
    if (!options.some(option => option.id === scope)) {
      options.push({
        id: scope,
        label: t('telegram.unknownLine'),
        phoneNumber: ''
      })
    }
  }
  return options
})
const lineScopeOptions = computed(() =>
  scopeOptions.value.map(option => ({
    id: option.id,
    label: option.label,
    details: option.phoneNumber || t('lines.cellularLine'),
    line: option.line
  }))
)

const tokenConfigured = computed(() => selectedUnit?.token_configured === true)
const validationError = computed(() => {
  if (!displayName.value.trim()) return t('telegram.enterName')
  if (!chatID.value.trim()) return t('telegram.enterChatID')
  if (!adminID.value.trim()) return t('telegram.enterAdminID')
  if (creating && !botToken.value.trim()) return t('telegram.tokenRequired')
  if (!assignedUserID.value) {
    return t('telegram.selectUser')
  }
  if (
    !allLines.value &&
    lineScopes.value.length === 0
  ) {
    return t('telegram.selectLine')
  }
  return ''
})

const formChanged = computed(() => {
  if (creating) return true
  const current = selectedUnit
  if (!current) return false
  const selectedScopes = allLines.value ? [] : [...new Set(lineScopes.value)].sort()
  const savedScopes = current.all_assigned_lines
    ? []
    : [...new Set(current.line_scopes)].sort()
  return (
    displayName.value.trim() !== current.display_name ||
    enabled.value !== current.enabled ||
    chatID.value.trim() !== current.chat_id ||
    adminID.value.trim() !== current.admin_id ||
    assignedUserID.value !== current.assigned_user_id ||
    allLines.value !== current.all_assigned_lines ||
    selectedScopes.length !== savedScopes.length ||
    selectedScopes.some((id, index) => id !== savedScopes[index]) ||
    incomingSMS.value !== current.incoming_sms ||
    missedCalls.value !== current.missed_calls ||
    Boolean(botToken.value.trim())
  )
})

function applyUnit(unit?: TelegramUnit): void {
  const scopes = [...new Set(unit?.line_scopes || [])]
  displayName.value = unit?.display_name || ''
  enabled.value = unit?.enabled ?? true
  chatID.value = unit?.chat_id || ''
  adminID.value = unit?.admin_id || ''
  assignedUserID.value =
    unit?.assigned_user_id ||
    (isAdmin.value
      ? users.value.find(
          user => user.id === sessionState.userID && user.enabled
        )?.id || users.value.find(user => user.enabled)?.id
      : sessionState.userID) ||
    ''
  allLines.value = unit ? unit.all_assigned_lines : true
  lineScopes.value = unit?.all_assigned_lines ? [] : scopes
  incomingSMS.value = unit?.incoming_sms ?? true
  missedCalls.value = unit?.missed_calls ?? true
  botToken.value = ''
  saveError.value = ''
  deleteConfirm.value = false
}

watch(
  [
    displayName,
    enabled,
    chatID,
    adminID,
    assignedUserID,
    allLines,
    lineScopes,
    incomingSMS,
    missedCalls,
    botToken
  ],
  () => {
    saveError.value = ''
    deleteConfirm.value = false
  },
  { deep: true }
)

function setAllLines(): void {
  allLines.value = true
  lineScopes.value = []
}

function selectAllLines(): void {
  if (allLines.value && lineScopes.value.length === 0) return
  setAllLines()
}

function toggleLineScope(lineID: string, checked: boolean): void {
  const scopes = checked
    ? [...new Set([...lineScopes.value, lineID])]
    : lineScopes.value.filter(scope => scope !== lineID)

  lineScopes.value = scopes
  allLines.value = scopes.length === 0
}

function normalizedLineScopes(): string[] {
  const scopes = [...new Set(lineScopes.value.filter(Boolean))]
  if (allLines.value || scopes.length === 0) {
    setAllLines()
    return []
  }
  allLines.value = false
  lineScopes.value = scopes
  return scopes
}

function changeAssignedUser(userID: string): void {
  assignedUserID.value = userID
  setAllLines()
}

async function submit(): Promise<void> {
  if (fixtureMode || saving.value || deleting.value || validationError.value) return
  saving.value = true
  saveError.value = ''
  try {
    const current = selectedUnit
    await saveTelegramUnit(
      {
        display_name: displayName.value,
        enabled: enabled.value,
        chat_id: chatID.value,
        admin_id: adminID.value,
        assigned_user_id: assignedUserID.value,
        line_scopes: normalizedLineScopes(),
        incoming_sms: incomingSMS.value,
        missed_calls: missedCalls.value,
        ...(botToken.value.trim() ? { bot_token: botToken.value.trim() } : {}),
        ...(current ? { revision: current.revision } : {})
      },
      current?.id
    )
    emit('close')
    showSuccess(t('telegram.saved'))
  } catch (error) {
    saveError.value =
      error instanceof ApiError && error.status === 403
        ? t('telegram.updateForbidden')
        : error instanceof Error
          ? error.message
          : t('telegram.saveFailed')
    showError(saveError.value)
  } finally {
    saving.value = false
  }
}

async function remove(): Promise<void> {
  const unit = selectedUnit
  if (fixtureMode || !unit || deleting.value || saving.value) return
  if (!deleteConfirm.value) {
    deleteConfirm.value = true
    return
  }

  deleting.value = true
  saveError.value = ''
  try {
    await deleteTelegramUnit(unit)
    emit('close')
  } catch (error) {
    saveError.value =
      error instanceof ApiError && error.status === 403
        ? t('telegram.deleteForbidden')
        : error instanceof Error
          ? error.message
          : t('telegram.deleteFailed')
  } finally {
    deleting.value = false
    deleteConfirm.value = false
  }
}

function loadEditor(): void {
  loadError.value = ''
  void waitForInitialLoad([async () => {
    try {
      await loadBootstrap()
      if (isAdmin.value) users.value = await gateway.listUsers()
      applyUnit(selectedUnit)
    } catch (error) {
      loadError.value = error instanceof Error ? error.message : t('telegram.loadFailed')
    }
  }])
}
onMounted(loadEditor)
</script>

<template>
  <SettingsLoadBoundary :loading="initialLoading" :error="Boolean(loadError)"
    :loading-title="t('telegram.loading')" loading-shape="form" :error-title="t('telegram.loadFailed')"
    :detail="loadError" retryable @retry="loadEditor">
    <section class="telegram-unit-editor">
      <form class="settings-form" @submit.prevent="submit">
        <div class="telegram-form-heading">
          <span class="telegram-form-heading__icon" aria-hidden="true">
            <Send :size="19" />
          </span>
          <span class="telegram-form-heading__copy">
            <h3>
              {{ displayName.trim() || (creating ? t('telegram.newBot') : t('telegram.unnamed')) }}
            </h3>
            <small>Telegram Bot</small>
          </span>
          <label class="compact-switch">
            <span>{{ t('telegram.enabled') }}</span>
            <input
              class="ui-switch ui-switch--compact"
              v-model="enabled"
              type="checkbox"
              role="switch"
              :disabled="saving || deleting"
            />
          </label>
        </div>

        <section class="telegram-editor-section telegram-bot-identity">
          <header class="telegram-editor-section__heading">
            <span class="telegram-editor-section__icon" aria-hidden="true">
              <KeyRound :size="17" />
            </span>
            <h4>{{ t('telegram.botSettings') }}</h4>
          </header>
          <div class="settings-form-grid">
            <label class="field">
              <span>{{ t('telegram.name') }}</span>
              <input
                v-model="displayName"
                type="text"
                autocomplete="off"
                :disabled="saving || deleting"
              />
            </label>
            <label class="field">
              <span>Chat ID</span>
              <input
                v-model="chatID"
                type="text"
                autocomplete="off"
                :disabled="saving || deleting"
              />
            </label>
            <label class="field">
              <span>{{ t('telegram.allowedUserID') }}</span>
              <input
                v-model="adminID"
                type="text"
                autocomplete="off"
                :disabled="saving || deleting"
              />
            </label>
            <label class="field">
              <span>Bot token</span>
              <input
                v-model="botToken"
                type="password"
                autocomplete="new-password"
                :placeholder="tokenConfigured ? t('telegram.configured') : ''"
                :disabled="saving || deleting"
              />
              <small class="field-status">
                {{ tokenConfigured ? t('telegram.configured') : t('telegram.notConfigured') }}
              </small>
            </label>
          </div>
        </section>

        <section v-if="isAdmin" class="telegram-editor-section telegram-access-source">
          <header class="telegram-editor-section__heading">
            <span class="telegram-editor-section__icon" aria-hidden="true">
              <UsersRound :size="17" />
            </span>
            <h4>{{ t('telegram.botOwner') }}</h4>
          </header>
          <label class="field telegram-user-select">
            <span>{{ t('telegram.assignedUser') }}</span>
            <SelectControl
              :model-value="assignedUserID"
              :options="assignedUserOptions"
              :label="t('telegram.assignedUser')"
              :placeholder="t('telegram.selectUser')"
              :disabled="saving || deleting"
              @change="changeAssignedUser"
            />
            <small>{{ t('telegram.botOwnerDescription') }}</small>
          </label>
        </section>

        <fieldset class="telegram-options">
          <legend class="sr-only">{{ t('telegram.notifications') }}</legend>
          <header class="telegram-editor-section__heading">
            <span class="telegram-editor-section__icon" aria-hidden="true">
              <Bell :size="17" />
            </span>
            <h4>{{ t('telegram.notifications') }}</h4>
          </header>
          <div class="telegram-event-options">
            <label :class="{ 'is-selected': incomingSMS }">
              <span class="telegram-event-option__icon" aria-hidden="true">
                <MessageSquareText :size="18" />
              </span>
              <strong>{{ t('telegram.incomingSMS') }}</strong>
              <input
                class="ui-check"
                v-model="incomingSMS"
                type="checkbox"
                :disabled="saving || deleting"
              />
            </label>
            <label :class="{ 'is-selected': missedCalls }">
              <span class="telegram-event-option__icon" aria-hidden="true">
                <PhoneMissed :size="18" />
              </span>
              <strong>{{ t('telegram.missedCalls') }}</strong>
              <input
                class="ui-check"
                v-model="missedCalls"
                type="checkbox"
                :disabled="saving || deleting"
              />
            </label>
          </div>
        </fieldset>

        <fieldset class="telegram-options telegram-line-scopes">
          <legend class="sr-only">{{ t('telegram.lineScope') }}</legend>
          <header class="telegram-editor-section__heading">
            <span class="telegram-editor-section__icon" aria-hidden="true">
              <CardSim :size="17" />
            </span>
            <h4>
              {{ t('telegram.userLines') }}
            </h4>
          </header>
          <SettingsLineScopeList
            :options="lineScopeOptions"
            :selected-ids="lineScopes"
            :all-selected="allLines"
            :all-label="t('telegram.allAssignedLines')"
            :all-description="t('telegram.allAssignedLinesDescription')"
            :disabled="saving || deleting"
            @select-all="selectAllLines"
            @toggle-line="toggleLineScope"
          />
          <p v-if="assignedUser && inheritedLineIDs.length === 0" class="telegram-scope-empty">
            {{ t('telegram.userHasNoLines') }}
          </p>
        </fieldset>

        <footer class="settings-form-actions">
          <button
            v-if="creating"
            class="secondary-button"
            type="button"
            :disabled="saving || deleting"
            @click="emit('close')"
          >
            <X :size="16" />
            <span>{{ t('common.cancel') }}</span>
          </button>
          <button
            v-else-if="selectedUnit"
            class="danger-button"
            type="button"
            :disabled="fixtureMode || saving || deleting"
            @click="remove"
          >
            <LoaderCircle v-if="deleting" class="spin" :size="16" />
            <Trash2 v-else :size="16" />
            <span>{{ deleteConfirm ? t('telegram.confirmDelete') : t('common.delete') }}</span>
          </button>
          <span v-else />

          <div class="settings-form-feedback">
            <p v-if="validationError" class="field-error" role="alert">{{ validationError }}</p>
            <p v-else-if="saveError" class="field-error" role="alert">{{ saveError }}</p>
          </div>

          <button
            class="primary-button"
            type="submit"
            :disabled="
              fixtureMode || saving ||
              deleting ||
              Boolean(validationError) ||
              (!creating && !formChanged)
            "
          >
            <LoaderCircle v-if="saving" class="spin" :size="17" />
            <Save v-else :size="17" />
            <span>{{ t('telegram.saveBot') }}</span>
          </button>
        </footer>
      </form>
    </section>
  </SettingsLoadBoundary>
</template>

<style scoped>
.telegram-form-heading__copy {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 2px;
}

.telegram-form-heading__copy h3 {
  margin: 0;
  color: var(--text);
  font-size: 14px;
  font-weight: 750;
}

.telegram-form-heading__copy small {
  color: var(--muted);
  font-size: 11px;
  font-weight: 550;
}


.telegram-unit-editor {
  min-width: 0;
}

.telegram-unit-editor .settings-form {
  width: 100%;
  max-width: 920px;
}

.telegram-form-heading {
  display: grid;
  min-height: 64px;
  align-items: center;
  grid-template-columns: 40px minmax(0, 1fr) auto;
  gap: 10px;
}

.telegram-form-heading__icon,
.telegram-editor-section__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--accent-strong);
  background: var(--accent-soft);
  border: 1px solid var(--success-border);
  border-radius: var(--radius-md);
}

.telegram-form-heading__icon {
  width: 36px;
  height: 36px;
}

.telegram-editor-section {
  min-width: 0;
  padding: 18px 0;
  border-top: 1px solid var(--border);
}

.telegram-bot-identity {
  border-top: 0;
}

.telegram-editor-section__heading {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 9px;
  margin-bottom: 14px;
}

.telegram-editor-section__icon {
  width: 30px;
  height: 30px;
  flex: 0 0 30px;
  border-radius: var(--radius-sm);
}

.telegram-editor-section__heading h4 {
  min-width: 0;
  flex: 1;
  margin: 0;
  color: var(--text);
  font-size: 13px;
  font-weight: 750;
}

.telegram-scope-save-state {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 5px;
  color: var(--accent-strong);
  font-size: 10px;
  font-weight: 700;
}

.telegram-bot-identity .settings-form-grid {
  gap: 16px;
  padding: 0;
}

.telegram-bot-identity .field {
  min-width: 0;
}

.telegram-bot-identity .field > input {
  width: 100%;
  min-width: 0;
}

.telegram-access-options {
  display: grid;
  gap: 10px;
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.telegram-access-options > label {
  position: relative;
  display: grid;
  min-width: 0;
  min-height: 76px;
  align-items: center;
  gap: 10px;
  padding: 11px 12px;
  color: var(--muted);
  cursor: pointer;
  grid-template-columns: 22px minmax(0, 1fr) 18px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}

.telegram-access-options > label:hover {
  border-color: var(--border-strong);
}

.telegram-access-options > label.is-selected {
  color: var(--accent-strong);
  background: var(--accent-soft);
  border-color: var(--accent-border-strong);
}

.telegram-access-options input {
  position: absolute;
  width: 1px;
  height: 1px;
  margin: -1px;
  overflow: hidden;
  opacity: 0;
}

.telegram-access-options label:has(input:focus-visible) {
  outline: 3px solid rgb(17 120 100 / 14%);
  outline-offset: 1px;
}

.telegram-access-options label > span {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 3px;
}

.telegram-access-options strong {
  color: var(--text);
  font-size: 12px;
}

.telegram-access-options small {
  color: var(--muted);
  font-size: 10px;
  line-height: 1.35;
}

.telegram-user-select {
  display: grid;
  max-width: 520px;
  gap: 6px;
  margin-top: 12px;
}

.telegram-user-select > small,
.telegram-scope-empty {
  color: var(--muted);
  font-size: 10px;
}

.telegram-line-scopes > .field-error {
  margin: 10px 0 0;
}

.telegram-options {
  display: block;
  max-height: none;
  padding: 18px 0;
}

.telegram-options .telegram-editor-section__heading {
  margin-bottom: 12px;
}

.telegram-event-options {
  display: grid;
  min-width: 0;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.telegram-event-options label {
  display: grid;
  min-width: 0;
  min-height: 52px;
  align-items: center;
  grid-template-columns: 32px minmax(0, 1fr) 18px;
  gap: 9px;
  padding: 8px 10px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  cursor: pointer;
}

.telegram-event-options label:hover,
.telegram-event-options label.is-selected {
  border-color: var(--accent-border-strong);
}

.telegram-event-options label.is-selected {
  background: var(--accent-soft);
}

.telegram-event-options label:has(input:focus-visible) {
  outline: 3px solid rgb(17 120 100 / 14%);
  outline-offset: 1px;
}

.telegram-event-option__icon {
  display: inline-flex;
  width: 32px;
  height: 32px;
  align-items: center;
  justify-content: center;
  color: var(--accent-strong);
  background: var(--accent-soft);
  border-radius: 50%;
}

.telegram-event-options strong {
  min-width: 0;
  overflow: hidden;
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.telegram-event-options input {
  width: 16px;
  height: 16px;
  margin: 0;
}

.telegram-scope-empty {
  margin: 0;
  padding: 12px;
  background: var(--surface-subtle);
  border: 1px dashed var(--border);
  border-radius: var(--radius-md);
  grid-column: 1 / -1;
}

.settings-form-actions {
  margin-top: 0;
}

@media (max-width: 860px) {

  .telegram-form-heading {
    min-height: 60px;
  }

  .telegram-bot-identity .settings-form-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .telegram-event-options,
  .telegram-access-options {
    grid-template-columns: minmax(0, 1fr);
  }
}

@container (max-width: 700px) {
  .telegram-bot-identity .settings-form-grid,
  .telegram-event-options {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 420px) {
  .telegram-form-heading {
    grid-template-columns: 34px minmax(0, 1fr) auto;
    gap: 8px;
  }

  .telegram-form-heading__icon {
    width: 32px;
    height: 32px;
  }

  .compact-switch {
    gap: 6px;
  }

  .compact-switch > span {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }

  .settings-form-actions {
    grid-template-columns: auto minmax(0, 1fr) auto;
    gap: 6px;
  }
}
</style>
