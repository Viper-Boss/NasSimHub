import { parsePhoneNumberFromString, isSupportedCountry, type CountryCode } from 'libphonenumber-js'
import { isRoamingNetwork, isVoiceServiceReady } from './operatorNetwork'
import type { LineSummary } from '../api/types'

function home(line:LineSummary) {
  const iso=line.home_country_iso?.toUpperCase()
  if(iso&&isSupportedCountry(iso))return iso
  if(line.home_operator_code?.startsWith('460'))return 'CN'
  if(line.phone_number?.startsWith('+'))return parsePhoneNumberFromString(line.phone_number)?.country
}

// An ambiguous national number can mean different destinations on different
// SIMs. Do not guess a country by looking at whichever SIM is selected.
function destination(number:string,lines:LineSummary[]){
  if(!/^\+?\d{7,17}$/.test(number))return
  const international=number.replace(/^00/,'+')
  let region:CountryCode|undefined
  if(!international.startsWith('+')){
    const countries=new Set(lines.map(home))
    if(countries.size!==1)return
    region=home(lines[0]!)
    if(!region)return
  }
  const parsed=parsePhoneNumberFromString(international,region)
  return parsed?.isValid()?parsed.country:undefined
}

function available(line:LineSummary,occupied:ReadonlySet<string>){
  if(!line.id||occupied.has(line.id)||line.module_only||line.emergency_only)return false
  if(line.capabilities?.dial!==true||line.capabilities?.media!==true)return false
  if(line.radio_desired_enabled_known&&!line.radio_desired_enabled)return false
  if(line.trust_notice?.enforced&&!line.trust_notice.outgoing_allowed)return false
  if(['failed','locked','disabled','disabling','searching','offline'].includes(line.state??''))return false
  return isVoiceServiceReady(line)||(line.registration_state_known&&line.registration_state==='registered')
}

// Only rank. Never mutate the dial draft, line selection, or call routing.
export function suggestLine(lines:LineSummary[],occupied:ReadonlySet<string>,target:string){
  const candidates=lines.filter(line=>available(line,occupied))
  if(candidates.length<2)return
  const country=destination(target,candidates)
  if(!country)return
  const ranked=candidates.map(line=>{
    const q=line.quota
    const minutes=q&&Number.isFinite(q.voice_total)&&q.voice_total>0&&Number.isFinite(q.voice_used)&&q.voice_used>=0?
      Math.max(0,Math.floor(q.voice_total-q.voice_used)):null
    const strength=line.signal_quality
    const signal=typeof strength==='number'&&Number.isFinite(strength)&&strength>=0&&strength<=100?Math.round(strength):null
    const same=home(line)===country
    const roaming=isRoamingNetwork(line)
    // Centre unreported evidence at neutral. Cap the minutes bonus to keep
    // a large allowance from defeating severe reception or roaming penalties.
    const score=(signal==null?0:signal-50)+(minutes==null?0:minutes===0?-35:Math.min(25,minutes))+
      (same?20:0)-(roaming?40:0)
    return {line,signal,minutes,same,roaming,score,country}
  }).sort((a,b)=>b.score-a.score)
  const best=ranked[0]!
  if(best.score-ranked[1]!.score<5||best.signal===0||
    (best.signal==null&&best.minutes==null&&!best.same))return
  return best
}
