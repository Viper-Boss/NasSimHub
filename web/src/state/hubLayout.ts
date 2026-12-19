import { reactive,watch } from 'vue'

export const homeGroups = ['metrics','stats','details'] as const
export type HomeGroup = typeof homeGroups[number]
export type Tile = {id:HomeGroup; visible:boolean; expanded:boolean}
const initial=():Tile[]=>homeGroups.map(id=>({id,visible:true,expanded:false}))
export const hubLayout=reactive({tiles:initial(),privacy:false,saveFailed:false})
let owner=''
export function loadHubLayout(user:string){
  owner=user
  hubLayout.saveFailed=false
  let tiles=initial()
  try {
    const data=JSON.parse(localStorage.getItem('hub.layout.'+owner)||'null')
    if(Array.isArray(data)&&data.length===3&&homeGroups.every(id=>data.some(t=>t.id===id))&&data.some(t=>t.visible===true))
      tiles=data.map(t=>({id:t.id,visible:t.visible===true,expanded:t.expanded===true}))
  }catch{hubLayout.saveFailed=true}
  loadQuiet(user)
  hubLayout.tiles=tiles
}
watch(()=>hubLayout.tiles,tiles=>{
  if(!owner)return
  try{localStorage.setItem('hub.layout.'+owner,JSON.stringify(tiles));hubLayout.saveFailed=false}catch{hubLayout.saveFailed=true}
},{deep:true})
export function setPrivacy(enable:boolean){
  hubLayout.privacy=enable
  document.documentElement.classList.toggle('hub-private',enable)
}

export type LocalQuiet={enabled:boolean;from:number;to:number;vip:string}
export const localQuiet=reactive<LocalQuiet>({enabled:false,from:23,to:7,vip:''})
function loadQuiet(user:string){
  let value:Partial<LocalQuiet>={}
  try{value=JSON.parse(localStorage.getItem('hub.silent.'+user)||'{}')??{}}catch{hubLayout.saveFailed=true}
  localQuiet.enabled=value.enabled===true
  localQuiet.from=Number.isInteger(value.from)?Number(value.from):23
  localQuiet.to=Number.isInteger(value.to)?Number(value.to):7
  // Phone exceptions are session-only. Do not write them to localStorage.
  try{localQuiet.vip=sessionStorage.getItem('hub.exceptions.'+user)||''}catch{localQuiet.vip=''}
}
watch(localQuiet,v=>{
  if(!owner)return
  try{
    localStorage.setItem('hub.silent.'+owner,JSON.stringify({enabled:v.enabled,from:v.from,to:v.to}))
    sessionStorage.setItem('hub.exceptions.'+owner,v.vip)
  }catch{hubLayout.saveFailed=true}
})
export function allowAlert(peer:string,hour=new Date().getHours()){
  if(hubLayout.privacy)return false
  const {enabled,from,to,vip}=localQuiet
  if(!enabled||!Number.isInteger(from)||!Number.isInteger(to)||from<0||from>23||to<0||to>23||from===to)return true
  const norm=(s:string)=>s.replace(/[\s()-]/g,'').replace(/^(?:\+86|0086)(?=1\d{10}$)/,'')
  if(peer&&vip.split(/[\n;,，；]+/).some(p=>norm(p)===norm(peer)))return true
  return !(from<to?hour>=from&&hour<to:hour>=from||hour<to)
}
