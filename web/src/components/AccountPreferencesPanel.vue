<script setup lang="ts">
import AccountSettingsPanel from './AccountSettingsPanel.vue'
import SkinPicker from './SkinPicker.vue'
import { Sun, Moon } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { appearance, toggleAppearance } from '../state/appearance'
const { t } = useI18n()
</script>

<template>
  <SkinPicker />
  <button type="button" class="homesim-appearance-setting" @click="toggleAppearance">
    <span>{{ t(appearance === 'dark' ? 'homesim.light' : 'homesim.dark') }}</span>
    <Sun v-if="appearance === 'dark'" :size="19" aria-hidden="true" />
    <Moon v-else :size="19" aria-hidden="true" />
  </button>
  <AccountSettingsPanel :show-identity="false" />
</template>

<style scoped>
.homesim-appearance-setting {
  cursor: pointer;
  user-select: none;
  width:100%;color:var(--text);text-align:start;min-height:60px;
}

.homesim-appearance-setting:focus-visible {
  outline: 2px solid var(--accent, #4f8cff);
  outline-offset: 2px;
}
</style>
