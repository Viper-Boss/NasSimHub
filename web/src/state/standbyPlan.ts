export type StandbyRoute = {
  address: string
  certificate: string
  calls: boolean
  sync_sms: boolean
  send_sms: boolean
}
type Device = {
  paths: { wifi?: { address: string; certificate: string }; usb?: { certificate: string } }
  online?: boolean
  in_call?: boolean
  policy: Pick<StandbyRoute, 'calls' | 'sync_sms' | 'send_sms'>
}
const version = 'NasSimHub.Standby.v1'

function privateAddress(ip: string) {
  const parts = ip.split('.').map(Number)
  return parts.length === 4 && parts.every(n => Number.isInteger(n) && n >= 0 && n <= 255) &&
    parts.join('.') === ip && (parts[0] === 10 || (parts[0] === 172 && parts[1]! >= 16 && parts[1]! <= 31) ||
      (parts[0] === 192 && parts[1] === 168))
}

export function exportPlan(devices: Device[]) {
  const routes = devices.flatMap(({paths, policy}) => paths.wifi ? [{
    address: paths.wifi.address, certificate: paths.wifi.certificate,
    calls: policy.calls, sync_sms: policy.sync_sms, send_sms: policy.send_sms
  }] : [])
  const data = JSON.stringify({version,routes},null,2)
  parsePlan(data)
  return data
}

export function parsePlan(text: string): StandbyRoute[] {
  if (text.length > 16384) throw Error()
  const doc = JSON.parse(text)
  if (doc?.version !== version || Object.keys(doc).length !== 2 || !Array.isArray(doc.routes) ||
      doc.routes.length < 1 || doc.routes.length > 16) throw Error()
  const pins = new Set<string>()
  const addresses = new Set<string>()
  return doc.routes.map((row: StandbyRoute) => {
    if (!row || Object.keys(row).length !== 5 || typeof row.address !== 'string' || !privateAddress(row.address) ||
        typeof row.certificate !== 'string' || !/^[0-9a-f]{64}$/i.test(row.certificate) ||
        [row.calls,row.sync_sms,row.send_sms].some(v => typeof v !== 'boolean')) throw Error()
    const pin = row.certificate.toLowerCase()
    if (pins.has(pin) || addresses.has(row.address)) throw Error()
    pins.add(pin)
    addresses.add(row.address)
    return {...row,certificate:pin}
  })
}

export type StandbyMode = 'takeover' | 'failback'
export type StandbyProof = { ticket: string; isolated: boolean; revoked: boolean; idle: boolean }

export function standbyRequest(row: StandbyRoute, direction: StandbyMode, claim?: {code: string; proof: StandbyProof}) {
  const paths = {wifi:{address:row.address,certificate:row.certificate}}
  const policy = {sync_sms:row.sync_sms, calls:row.calls, send_sms:row.send_sms, forward_sms:false}
  if (!claim) return { action:'standby_check', paths, policy, standby: {direction} }
  const {code,proof} = claim
  if (!/^\d{6}$/.test(code) || !proof.ticket || !proof.isolated || !proof.revoked || !proof.idle) throw Error()
  return {action:'standby_claim',paths,code,policy,standby:{direction,...proof}}
}
