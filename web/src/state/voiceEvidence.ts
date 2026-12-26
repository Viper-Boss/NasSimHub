import { imsText } from '../i18n/fleetVitals'
import type { CallSession, DeviceHardwareConfiguration, LineSummary } from '../api/types'
import { isRegisteredNetwork } from '../utils/operatorNetwork'
import { detailedServingTechnologyLabel } from '../utils/radioAccess'

type VoiceEvidence = {
  line: LineSummary
  hardware: DeviceHardwareConfiguration
  ims?: DeviceHardwareConfiguration['node_voice']
  session: CallSession | null
  bearer: string
}

export function voiceEvidence(
  {line,hardware,ims,session,bearer}: VoiceEvidence,
  playback: { callID:string; lineID?:string; codec:string; active:boolean },
  zh: boolean,
  now=Date.now()
):[string,string,number?][] {
  const unknown=zh?'未上报':'Not reported'
  const match=hardware.line_id===line.id
  const tech=detailedServingTechnologyLabel(line.serving_radio ?? (match?hardware.details.serving_radio:undefined),
    line.access_technologies ?? (match?hardware.details.access_technologies:undefined))
  // RustSimHub reports the modem state and radio bitmask even when a
  // separate ModemManager registration code is unavailable.
  const registration=line.registration_state_known?line.registration_state:line.state??''
  const registered=isRegisteredNetwork(line)||registration==='registered'
  const offline=['idle','searching','denied','unregistered'].includes(registration)
  const access=line.emergency_only?(zh?'仅限紧急呼叫':'Emergency only'):
    registered?[tech,zh?'已驻网':'Registered'].filter(Boolean).join(' · '):
      offline?(zh?'未驻网':'Not registered'):unknown
  // Only a device-originated, bounded sample is evidence of IMS registration.
  // A policy switch, an IMS profile or LTE signal cannot establish it.
  const at=Date.parse(ims?.checked_at??'')
  const valid=match&&Number.isFinite(at)&&at<=now&&now-at<=86400000
  const result=valid?ims?.result:undefined
  const imsStatus=result==='volte'?'VoLTE':result==='vowifi'?'VoWiFi':
    result==='unregistered'?(zh?'未注册':'Unregistered'):result && result!=='unknown'?imsText(result,zh?'zh':'en'):unknown
  const active=session?.phase==='active'&&session.line_id===line.id
  const idle=zh?'无进行中的通话':'No active call'
  const remote=active&&session.id===playback.callID&&line.id===playback.lineID&&playback.active?playback.codec:''
  return [
    [zh?'蜂窝驻网':'Cellular access',access],
    [zh?'上次 IMS 检测':'Last IMS check',imsStatus,valid?at:undefined],
    [zh?'实际通话承载':'Call bearer',active?bearer||unknown:idle],
    [zh?'运营商编码':'Carrier codec',active?session?.carrier_codec||unknown:idle],
    [zh?'浏览器编码':'Browser codec',active?remote||unknown:idle]
  ]
}
