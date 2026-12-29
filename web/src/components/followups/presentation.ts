import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { bootstrapResource, capabilityReason, lineCanPlaceVoiceCall, lineForKey, lineLabel } from '../../state/workspace'
import { lineTone } from '../../utils/lineTone'
import { isContactPhoneCandidate } from '../../utils/communicationAddress'
import type { Item } from './model'

export function describeLine(id: string, fallback: string) {
  const line = lineForKey(id)
  const name = line && lineLabel(line) || fallback + ' · ' + id.slice(-4)
  return {
    id,
    name,
    parts: /^(.+?)\s+(\+\d[\d ()-]{5,})$/.exec(name),
    color: lineTone(line ?? { id, line_color: '' }).border,
    live: !!bootstrapResource.data?.lines.some(item => item.id === id)
  }
}

export function canReturnCall(row: Item) {
  if ((row.kind !== 'missed' && row.kind !== 'call') || !isContactPhoneCandidate(row.peer)) return false
  const live = bootstrapResource.data?.lines.find(line => line.id === row.line_id)
  return !!live && lineCanPlaceVoiceCall(live) && !capabilityReason('dial')
}

export function useStamp() {
  const { locale } = useI18n()
  const format = computed(() => new Intl.DateTimeFormat(locale.value, {
    month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false
  }))
  return (time: number) => {
    if (!time) return '—'
    const day = new Date(time)
    return day.getFullYear() === new Date().getFullYear() ? format.value.format(day) : day.toLocaleString(locale.value)
  }
}
