<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Inbox, Search } from '@lucide/vue'
import { noticesLabel, panel } from './launch'
const { t, locale } = useI18n()
</script>
<template>
  <button type="button" class="secondary-button notice-trigger" @click="panel='notices'">
    <Inbox :size="17" />{{ noticesLabel(locale) }}
  </button>
  <button type="button" class="secondary-button mobile-find" :aria-label="t('shell.globalSearch')" @click="panel='search'"><Search :size="17" /></button>
</template>
<style scoped>
.notice-trigger {gap:7px}
.mobile-find {display:none}
@media(max-width:860px){.mobile-find{display:inline-flex}}
</style>
