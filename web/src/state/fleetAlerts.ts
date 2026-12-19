import {computed, ref, watch, type Ref} from 'vue'
import {fixtureMode,writeJSON} from '../api/client'
import {sessionState} from './session'
import {showBrowserNotification} from './browserNotifications'
import {issues,fleetWord} from '../i18n/fleetHealth'

export function alertCodes(data:unknown){
  const result:Record<string,number>={}
  if(!data || typeof data!=='object' || !('alerts' in data) || !data.alerts || typeof data.alerts!=='object')return result
  for(const [code,count] of Object.entries(data.alerts)){
    if(Object.hasOwn(issues,code)&&typeof count==='number'&&Number.isInteger(count)&&count>0&&count<=16)result[code]=count
  }
  return result
}

// Poll the NAS cache, not individual modems. Session changes cancel stale
// requests and invalidate suppression timers and previous health observations.
export function useFleetAlerts(locale:Ref<string>,open:()=>void){
  const current=ref<Record<string,number>>({})
  const text=computed(()=>Object.entries(current.value).map(([key,n])=>
    issues[key]?.[locale.value.startsWith('zh')?0:1]+' × '+n).join(' · '))
  watch(()=>[sessionState.status,sessionState.role,sessionState.userID] as const,([status,role,id],_,cleanup)=>{
    current.value={}
    if(fixtureMode||status!=='authenticated'||role!=='admin'||!id)return
    const ctrl=new AbortController()
    let active=false,lastSent=0
    async function poll(){
      if(active||ctrl.signal.aborted)return
      active=true
      try{
        const result=await writeJSON('/api/v1/nodes/rustsimhub-transport','POST',{action:'alert_counts'},200,ctrl.signal,12000)
        if(ctrl.signal.aborted)return
        const next=alertCodes(result)
        const increased=Object.entries(next).some(([k,n])=>n>(current.value[k]??0))
        current.value=next
        if(increased&&Date.now()-lastSent>60000){
          if(showBrowserNotification({title:'NasSimHub',tag:'fleet-alert',body:fleetWord(locale.value,'deviceAlert')+text.value,onClick:()=>{
            if(!ctrl.signal.aborted){window.focus();open()}
          }}))lastSent=Date.now()
        }
      }catch{/* Unavailable or older NAS: never convert transport errors into hardware alerts. */}
      finally{active=false}
    }
    const timer=setInterval(()=>void poll(),20000)
    cleanup(()=>{clearInterval(timer);ctrl.abort()})
    void poll()
  },{immediate:true})
  return text
}
