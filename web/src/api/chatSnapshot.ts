import { fixtureMode, get, getNKNChatMessages, type NKNChatMessage } from './client'

// Poll by revision: receipts and deletes can change records without advancing time.
export async function getChatSnapshot(revision:string) {
  if(fixtureMode) return {messages:await getNKNChatMessages(),revision:'',unchanged:false}
  const data=await get('/api/v1/nkn/chat/messages?revision='+encodeURIComponent(revision)) as {
    revision?:string; unchanged?:boolean; messages?:NKNChatMessage[]
  }
  if(data.unchanged===true && revision && data.revision===revision)return {messages:[],revision,unchanged:true}
  if(!Array.isArray(data.messages))throw new Error('Invalid chat snapshot')
  return {messages:data.messages,revision:data.revision||'',unchanged:false}
}
