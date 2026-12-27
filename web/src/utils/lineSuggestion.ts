import { parsePhoneNumberFromString, isSupportedCountry, type CountryCode } from 'libphonenumber-js'
import { isRoamingNetwork, isVoiceServiceReady } from './operatorNetwork'
import type { SimRecord } from './simAssets'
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
export type Routing = {cards:SimRecord[]; selected:string; hour:number; now:number}
export function suggestLine(lines:LineSummary[],occupied:ReadonlySet<string>,target:string,rules?:Routing){
  const cards=new Map(rules?.cards.map(c=>[c.id,c]))
  const primary=cards.get('line:'+rules?.selected)
  const candidates=lines.filter(line=>{
    if(!available(line,occupied))return false
    const card=cards.get('line:'+line.id)
    return !card?.blockRoamingCalls||(!isRoamingNetwork(line)&&line.registration_state_known&&['home','home-csfb-not-preferred'].includes(line.registration_state))
  })
  const standby=primary?.backupLine && !candidates.some(l=>l.id===rules?.selected)
    ? candidates.find(l=>l.id===primary?.backupLine) : undefined
  if(candidates.length<2&&!standby)return
  // Retain national-number ambiguity checks across the unavailable primary.
  if(standby && !lines.some(l=>l.id===rules?.selected) && !/^(\+|00)/.test(target))return
  const country=destination(target,standby ? lines.filter(l=>l.id===rules?.selected||l.id===standby.id):candidates)
  if(!country)return
  const ranked=candidates.map(line=>{
    const q=line.quota
    const card=cards.get('line:'+line.id)
    const a=card?.routeFrom,b=card?.routeTo,h=rules?.hour
    const timed=a!=null&&b!=null&&h!=null&&h>=0&&(a<b?h>=a&&h<b:h>=a||h<b)
    const prefix=(a==null||timed)&&!!card?.preferredPrefixes?.split(/[,，]/).some(p=>{
      const value=p.trim().replace(/^00/,'+')
      const dst=target.replace(/^00/,'+')
      return !!value && (dst.startsWith(value)||(country==='CN'&&dst.startsWith('+86')&&dst.slice(3).startsWith(value)))
    })
    const qReading=card?.history.filter(r=>r.minutes!=null && rules && Date.parse(r.at)<=rules.now && rules.now-Date.parse(r.at)<7*86400000)
      .sort((a,b)=>Date.parse(b.at)-Date.parse(a.at))[0]
    const minutes=qReading?.minutes??(q&&Number.isFinite(q.voice_total)&&q.voice_total>0&&Number.isFinite(q.voice_used)&&q.voice_used>=0?
      Math.max(0,Math.floor(q.voice_total-q.voice_used)):null)
    const strength=line.signal_quality
    const signal=typeof strength==='number'&&Number.isFinite(strength)&&strength>=0&&strength<=100?Math.round(strength):null
    const same=home(line)===country
    const roaming=isRoamingNetwork(line)
    // Centre unreported evidence at neutral. Cap the minutes bonus to keep
    // a large allowance from defeating severe reception or roaming penalties.
    const backup=line.id===standby?.id
    const carrier=card?.carrier?.trim() || line.home_operator_name || line.operator
    const homeMatch=!!card?.preferHomeCarrier && !!carrier && !roaming && line.registration_state_known && line.registration_state==='home'
    const score=(prefix?55:0)+(timed?15:0)+(homeMatch?20:0)+(backup?250:0)+(signal==null?0:signal-50)+(minutes==null?0:minutes===0?-35:Math.min(25,minutes))+
      (same?20:0)-(roaming?40:0)
    return {line,signal,minutes,same,roaming,score,country,backup,timed,prefix,homeMatch,carrier}
  }).sort((a,b)=>b.score-a.score)
  const best=ranked[0]!
  if((ranked[1]&&best.score-ranked[1].score<5)||best.signal===0||
    (!best.backup&&!best.prefix&&best.signal==null&&best.minutes==null&&!best.same))return
  return best
}
