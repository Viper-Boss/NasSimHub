import { writeJSON } from './client'

export type Report = { from:number; to:number; alerts?:number; lines:{line:string;important:number;missed:number;notes:number}[] }
export type AssistantState = {
 version:string; provider_version:string; used:number; key_set:boolean; local:boolean; asr:boolean; last:Report|null
 service:{base:string;model:string;limit:number}
 preferences:{lines:string[];external:boolean;provider:string;report:boolean;at:string;quiet_start:string;quiet_end:string;zone:string}
}
export function assistant<T>(action:string,fields:Record<string,unknown>,signal:AbortSignal){
 return writeJSON('/api/v1/assistant','POST',{...fields,action},200,signal,65000) as Promise<T>
}
export const languages = ['zh','en','ja','ko','de','es','fr','ru','it','pt'].map((value,i)=>({
 value,label:['中文','English','日本語','한국어','Deutsch','Español','Français','Русский','Italiano','Português'][i]!
}))
