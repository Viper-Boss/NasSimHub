import type { LineSummary } from '../api/types'
import { translate } from '../i18n'
import { formatPhoneNumber } from './format'
import { isRoamingNetwork } from './operatorNetwork'
import { cnCarrierOf, cnOperatorNameOf } from './phoneRegion'

export type LineTagLine = Pick<LineSummary, 'id' | 'line_label' | 'line_color'>

type DisplayLine = Pick<LineSummary, 'id'> & Partial<LineSummary>

// A draft needs a value snapshot. A bootstrap refresh may mutate the same
// reactive object in place. Keep these identifiers in memory, never in labels,
// storage, routes or requests.
export type LineIdentity = Pick<LineSummary, 'iccid' | 'imsi' | 'device_imei'>

export function lineIdentitySnapshot(line?: LineIdentity): LineIdentity | undefined {
  if (!line) return undefined
  return {
    iccid: line.iccid?.trim() || '',
    imsi: line.imsi?.trim() || '',
    device_imei: line.device_imei?.trim() || ''
  }
}

/** Missing lines are dealt with separately by the draft's availability guard. */
export function lineIdentityChanged(before?: LineIdentity, now?: LineIdentity): boolean {
  const original = lineIdentitySnapshot(before)
  const current = lineIdentitySnapshot(now)
  if (!original || !current) return false
  if (original.iccid && original.iccid !== current.iccid) return true
  if (original.imsi && original.imsi !== current.imsi) return true
  // A stable SIM can move between devices. A different device is a reason
  // to reconfirm only when the original SIM identifiers were both unavailable.
  return !original.iccid && !original.imsi &&
    Boolean(original.device_imei) && original.device_imei !== current.device_imei
}

export function hasSIMIdentity(line?: LineIdentity): boolean {
  return Boolean(line?.iccid?.trim() || line?.imsi?.trim())
}

function carrierName(...candidates: (string | undefined)[]): string {
  for (const candidate of candidates) {
    const value = candidate?.trim()
    if (!value) continue
    const mapped = cnOperatorNameOf(value)
    if (mapped) return mapped
    if (!/^\d+$/.test(value)) return value
  }
  return ''
}

export function lineDisplayNumber(line?: DisplayLine): string {
  const raw = line?.phone_number?.trim() || ''
  const region = line?.home_country_iso?.trim() ||
    (line?.home_operator_code?.startsWith('460') ? 'CN' : '')
  return formatPhoneNumber(raw, region, true)
}

export function lineDisplayCarrier(line?: DisplayLine): string {
  if (!line) return ''
  const home = carrierName(line.home_operator_name, line.home_operator_code)
  const serving = isRoamingNetwork(line) ? '' : carrierName(
    line.operator, line.serving_operator_name, line.serving_operator_code
  )
  if (home || serving) return home || serving

  // Some modules supply only the phone number. Use the original mainland
  // China allocation only when there is no reported carrier to prefer.
  const number = lineDisplayNumber(line)
  return number.startsWith('+86') ? cnCarrierOf(number) : ''
}

export function lineDisplayAlias(line: DisplayLine): string {
  const alias = line.line_label?.trim() || ''
  if (!alias) return ''
  const lower = alias.toLocaleLowerCase()
  return [line.model, line.device_name, lineDisplayNumber(line), lineDisplayCarrier(line)]
    .some(value => value?.trim().toLocaleLowerCase() === lower) ? '' : alias
}

export function lineDisplayName(line: DisplayLine): string {
  const carrier = lineDisplayCarrier(line)
  const number = lineDisplayNumber(line)
  if (number) return [carrier, number].filter(Boolean).join(' ')

  const identifier = line.id.trim()
  const fallback = identifier
    ? translate('runtime.lineSuffix', { suffix: identifier.slice(-4) })
    : translate('runtime.unnamedLine')
  return [carrier, fallback].filter(Boolean).join(' · ')
}

export function lineDisplayLabel(line: DisplayLine): string {
  return [lineDisplayName(line), lineDisplayAlias(line)].filter(Boolean).join(' · ')
}

export function normalizedPhoneIdentity(value: string | undefined): string {
  const source = value?.trim() || ''
  if (!source) return ''
  const compact = source.replace(/[\s().\-/]/g, '')
  if (/^\+[1-9]\d{7,14}$/.test(compact)) return compact
  return source.toLocaleLowerCase()
}

export function phoneIdentitiesMatch(
  left: string | undefined,
  right: string | undefined
): boolean {
  const leftIdentity = normalizedPhoneIdentity(left)
  return leftIdentity !== '' && leftIdentity === normalizedPhoneIdentity(right)
}

export function lineTagLine(
  line: LineSummary | undefined,
  lineID: string
): LineTagLine {
  if (line) return line
  return {
    id: lineID.trim(),
    line_label: ''
  }
}

export function lineTagFallback(
  line: LineSummary | undefined,
  lineID?: string
): string {
  if (line) return lineDisplayLabel(line)
  const identifier = lineID?.trim()
  return identifier
    ? translate('runtime.lineSuffix', { suffix: identifier.slice(-4) })
    : translate('lines.unknownLine')
}
