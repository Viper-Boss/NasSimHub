<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AiTranslation from './AiTranslation.vue'
import SourceReminder from './followups/SourceReminder.vue'
import { voiceCopy, type RecordingNote } from './recordingTranscript'
import { recordingText } from '../i18n/recordingCenter'

const props = defineProps<{ note: RecordingNote; contact: string }>()
const { locale } = useI18n()
const copy = computed(() => voiceCopy(locale.value))
const reviewed = ref(false)
const schedule = ref(false)
watch(() => [props.note.call, props.note.segment, props.note.at, props.note.transcript, props.contact], () => {
  reviewed.value = false
  schedule.value = false
}, { flush: 'sync' })
</script>

<template>
  <div class="brief">
    <dl>
      <dt>{{ copy.contact }}</dt><dd>{{ contact }}</dd>
      <dt>{{ copy.purpose }}</dt><dd>{{ note.summary || copy.unknown }}</dd>
      <dt>{{ recordingText(locale).tasks }}</dt>
      <dd>
        <ul v-if="note.tasks?.length"><li v-for="task in note.tasks" :key="task">{{ task }}</li></ul>
        <template v-else>{{ copy.unknown }}</template>
      </dd>
      <dt>{{ copy.time }}</dt><dd>{{ note.times?.join(' · ') || copy.unknown }}</dd>
    </dl>
    <strong>{{ copy.original }}</strong>
    <p tabindex="0">{{ note.transcript }}</p>
    <small v-if="!note.cues?.length">{{ copy.untimed }}</small>
    <AiTranslation :line-id="note.line" :text="note.transcript" kind="call" />
    <label><input v-model="reviewed" type="checkbox" class="ui-check" />{{ copy.review }}</label>
    <small>{{ copy.reminder }}</small>
    <button class="secondary-button" type="button" :disabled="!reviewed" @click="schedule = reviewed">{{ copy.remind }}</button>
    <SourceReminder v-if="schedule && reviewed" kind="call" :source-id="note.call" @close="schedule = false" />
  </div>
</template>

<style scoped>
.brief {display:grid;gap:9px;font-size:14px;margin:12px 0;overflow-wrap:anywhere;line-height:1.6}
dl {display:grid;grid-template-columns:minmax(65px,24%) 1fr;gap:6px 12px;background:var(--accent-soft);border-radius:10px;padding:12px;margin:0}
dd,ul,p {margin:0}
ul {padding-inline-start:16px}
p {white-space:pre-wrap;max-height:32dvh;overflow:auto}
dt,small {color:var(--muted)}
label {display:flex;align-items:center;gap:8px}
button {justify-self:start;white-space:normal}
</style>
