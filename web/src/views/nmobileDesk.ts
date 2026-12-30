import { onBeforeUnmount, reactive, ref, watch, type Ref } from 'vue'
import { fixtureMode, writeJSON } from '../api/client'
import { account } from '../components/daily/api'

interface Thread {peer:string; draft:string; pinned:boolean}
interface Snapshot {revision:string;threads:Thread[]}
const endpoint='/api/v1/nkn/chat/preferences'

// Store only plain text and pins. A failed read or version conflict must never
// cause a blind overwrite of the NAS copy. Pending files stay in this tab.
export function useChatDesk(active: Ref<string>, state:{draft:string}) {
  const drafts=reactive(new Map<string,string>())
  const pins=reactive(new Set<string>())
  const unsaved=ref(false)
  const owner=account.value
  let revision:string|undefined
  let dirty=false, saving=false, stopped=false, importing=false
  let timeout:ReturnType<typeof setTimeout>|undefined
  const current=()=>!!owner && account.value===owner && !fixtureMode

  async function flush(){
    clearTimeout(timeout)
    if(saving||!dirty||revision===undefined||!current())return
    const threads=Array.from(new Set([...drafts.keys(),...pins]),peer=>({
      peer,draft:drafts.get(peer)||'',pinned:pins.has(peer)
    }))
    if(threads.length>32||threads.some(t=>new TextEncoder().encode(t.draft).length>2000)){
      unsaved.value=true
      return
    }
    dirty=false
    saving=true
    try{
      const result=await writeJSON(endpoint,'POST',{action:'save',revision,threads},200) as Snapshot
      if(!result?.revision)throw Error()
      revision=result.revision
      unsaved.value=false
    }catch{
      dirty=true
      unsaved.value=true
      return
    }finally{ saving=false }
    if(dirty)void flush()
  }
  watch([drafts,pins],()=>{
    if(!current()||importing)return
    dirty=true
    clearTimeout(timeout)
    timeout=setTimeout(()=>void flush(),450)
  },{flush:'sync'})
  watch(()=>state.draft,value=>{
    if(active.value){
      if(value)drafts.set(active.value,value)
      else drafts.delete(active.value)
    }
  },{flush:'sync'})

  async function restore(){
    if(!current()||stopped)return
    if(revision!==undefined)return flush()
    try{
      const result=await writeJSON(endpoint,'POST',{action:'read'},200) as Snapshot
      if(!current()||stopped||revision!==undefined)return
      if(typeof result.revision!=='string'||!Array.isArray(result.threads))throw Error()
      if(dirty && result.threads.length){unsaved.value=true;return}
      importing=true
      for(const t of result.threads){
        if(t.draft)drafts.set(t.peer,t.draft)
        if(t.pinned)pins.add(t.peer)
      }
      if(active.value&&!state.draft)state.draft=drafts.get(active.value)||''
      revision=result.revision
      unsaved.value=false
      void flush()
    }catch{unsaved.value=true}
    finally{importing=false}
  }
  watch(account,()=>{
    stopped=true
    revision=undefined
    active.value=''
    state.draft=''
    drafts.clear()
    pins.clear()
  },{flush:'sync'})
  onBeforeUnmount(()=>{stopped=true;void flush()})
  return {drafts,pins,unsaved,restore}
}
