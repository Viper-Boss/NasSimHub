import { fixtureMode, get, writeJSON } from './client'
import { hubBase } from './hubExtras'

export type CallerKind = 'spam' | 'fraud' | 'marketing'
export type ScreeningRules = {
  directory:string[]; marks:{number:string;kind:CallerKind}[]
  lookup:boolean; rejectLocal:boolean; rejectRemote:boolean
}
export type HubOptions = {
  screening:ScreeningRules
  backupAt:string; incremental:boolean; drillDays:number
  mailbox:boolean; localVoiceASR:boolean; voiceNotify:boolean
  maintenance:boolean; maintenanceFrom:string; maintenanceTo:string
  clipDays:number; logDays:number
  enabled:boolean; temp:number; ram:number; disk:number; channel:string; fallback?:string; daily:boolean; heartbeat:boolean; repair:number
  backup:boolean; recordings:boolean; keep:number; quiet:boolean; from:number; to:number; zone:string
  vip:string[]; filter:boolean; deny:string[]; assistant:boolean; unknownOnly:boolean; delay:number; duration:number; greeting:string; pushSummary:boolean
}
export const defaults = ():HubOptions => ({
  screening:{directory:[],marks:[],lookup:false,rejectLocal:false,rejectRemote:false},
  backupAt:'',incremental:false,drillDays:0,
  mailbox:false,localVoiceASR:false,voiceNotify:false,
  maintenance:false,maintenanceFrom:'03:00',maintenanceTo:'05:00',
  clipDays:0,logDays:0,
  enabled:true,temp:80,ram:90,disk:90,channel:'',daily:false,heartbeat:false,repair:0,
  backup:false,recordings:false,keep:3,quiet:false,from:23,to:7,zone:'Asia/Shanghai',
  vip:[],filter:false,deny:[],assistant:false,unknownOnly:true,delay:20,duration:120,greeting:'您好，机主暂时不方便接听，请说明来意和回电时间。',pushSummary:false
})
export type Sample={
  at:number;agent:boolean;nkn:string;dht:string;peers:number;bluetooth:string;lines:number;signals:Record<string,number>;temp:number|null;disk:number|null;ram:number|null
  cpu?:number|null;databaseMs?:number|null;clipDisk?:number|null;freeBytes?:number|null;clipFreeBytes?:number|null
  issues?:Record<string,string>
}
export type HubEvent={at:number;level:string;text:string}
export type SpeechCue={start:number;end:number;text:string}
export type HubNote={voice_id?:string;tasks?:string[];cues?:SpeechCue[];local?:boolean;segment?:string;at:number;call:string;source:string;summary:string;transcript:string}
export type HubArchive={
  incremental?:boolean;reused_files?:number;counts?:HubBackupDrillReport['counts']
  at:number;name:string;size:number
  has_manifest?:boolean;format_version?:number
  recording_index_count?:number;recording_files_included?:number;missing_recording_files?:number
}
export type HubBackupSummary={
  retention_count:number;archive_count:number;total_bytes:number
  last_success_at:number;last_failed_at?:number;last_error?:string
  reauthorization_required:string[]
}
export type HubBackupDrillReport={
  recording_index_queryable:boolean
  verified:boolean;format_version:number;created_at:string;sqlite_integrity:string
  counts:{contacts:number;messages:number;calls:number;recording_index_count:number;recording_files_included:number;missing_recording_files:number;settings_files:number}
  missing_recordings?:string[];structural_audio_files:number;unreadable_audio_files?:string[]
  contacts_queryable:boolean;messages_queryable:boolean;calls_queryable:boolean
  reauthorization_required:string[];warnings?:string[]
}
export type HubStatus={
  localAssistantReady?:boolean;spamLookupReady?:boolean;callConsent?:boolean
  greetingReady?:boolean;localVoiceReady?:boolean
  localRecordingReady?: boolean
  ready:boolean; busy:boolean; assistantReady:boolean; voiceReady:boolean; heartbeatReady:boolean
  journal:{events:HubEvent[]|null;samples:Sample[]|null;readAt:number;lastBackup:number;lastBackupFailedAt?:number;lastBackupError?:string;beat:number;warnings:Record<string,boolean>
    lastDrill?:{at:number;name:string;auto:boolean;verified:boolean;counts:HubBackupDrillReport['counts'];structural:number}}
  backups:HubArchive[];backupSummary?:HubBackupSummary;inbox:HubNote[]|null
}
export function rotationPreview(list:HubArchive[],keep:number) {
  return Number.isInteger(keep)&&keep>=1&&keep<=10 ? list.slice(keep-1) : []
}
export async function verifyHubBackup(name:string):Promise<HubBackupDrillReport>{
  if(fixtureMode)throw new Error('fixture')
  return writeJSON(hubBase+'/action','POST',{action:'verify-backup',name},200,undefined,180000) as Promise<HubBackupDrillReport>
}
export async function hubStatus():Promise<HubStatus>{
  if(!fixtureMode)return await get(hubBase+'/status') as HubStatus
  const now=Date.now()
  return {ready:true,busy:false,assistantReady:false,voiceReady:false,heartbeatReady:false,backups:[],inbox:[],
    journal:{readAt:0,lastBackup:0,beat:0,warnings:{},events:[{at:now-230000,level:'info',text:'演示数据 · 网关启动'},{at:now-370000,level:'ok',text:'演示数据 · 通信线路已恢复'}],
      samples:Array.from({length:48},(_,i)=>({at:now-(47-i)*60000,agent:true,nkn:'active',dht:'active',peers:3,bluetooth:'演示 · 已启用',lines:2,signals:{'线路 1':Math.round(75+7*Math.sin(i/3)),'线路 2':Math.round(52+6*Math.cos(i/4))},temp:43,ram:65,disk:45}))}}
}
export async function voicemail(payload:{action:'delete';id:string}|{action:'greeting';notice:boolean;wav:string}){
  if(fixtureMode)throw new Error('fixture')
  return writeJSON(hubBase+'/voicemail','POST',payload,200,undefined,32000)
}
export async function runHubAction(action:'read'|'backup'|'clear-inbox'){
  if(fixtureMode)throw new Error('fixture')
  return writeJSON(hubBase+'/action','POST',{action},200,undefined,180000)
}
export function phoneList(value:string){return value.split(/[\s,，;；]+/).map(p=>p.trim()).filter(Boolean)}
export function safeReport(s:HubStatus){
  const j=s.journal
  return JSON.stringify({observed:new Date().toISOString(),ready:s.ready,backupCount:s.backups.length,alerts:Object.values(j.warnings??{}).filter(Boolean).length,
    eventTypes:(j.events??[]).map(({at,level})=>({at,level})),
    samples:(j.samples??[]).map(({at,agent,nkn,dht,lines,ram,disk,temp,peers,signals})=>({at,agent,nkn,dht,lines,ram,disk,temp,peers,signal:Object.values(signals??{})}))},null,2)
}
