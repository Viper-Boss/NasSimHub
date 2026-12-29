<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { ArrowLeft, Check, CheckCheck, Clock, Copy, AtSign, ArrowDown, ArrowRight, ChevronUp, ChevronDown, ContactRound, Fingerprint, HardDrive, MessagesSquare, Pin, Plus, QrCode, RefreshCw, Reply, ShieldCheck, SquarePen, X, Search, Send, Trash2, UserRoundPen } from '@lucide/vue'
import {
  gateway,
  getNKNSettings, fixtureMode,
  sendNKNChatMessage,
  clearNKNChatMessages,
  type NKNChatMessage
} from '../api/client'
import { loadNknPeerNotes, nknPeerNotes, saveNknPeerNote } from '../state/nknPeerNotes'
import type { Contact } from '../api/types'
import PageContentFrame from '../components/PageContentFrame.vue'
import SelectControl from '../components/SelectControl.vue'
import { requestConfirmation } from '../state/confirmation'

import { useChatDesk } from './nmobileDesk'
import {chatCopy} from './nmobileCopy'
import {getChatSnapshot} from '../api/chatSnapshot'
import { account, chatJump } from '../components/daily/api'
import NMobileAttachment from './NMobileAttachment.vue'
import { attachmentCopy, type LocalAttachment } from './nmobileMedia'
const { t, locale } = useI18n()
const mediaCopy=computed(()=>attachmentCopy(locale.value))
const pendingFile=ref<LocalAttachment>()
const preparing=ref(false)
const route = useRoute()

type ChatStatus = NonNullable<NKNChatMessage['status']>
interface ChatItem extends NKNChatMessage {
  status: ChatStatus
  localId: string
  failed?: boolean
}

const state = reactive({
  messages: [] as ChatItem[],
  peer: '',
  draft: '',
  loading: false,
  sending: false,
  error: '',
  loaded: false
})

// Address -> local name lives in a shared store, so a rename here also shows
// on the contacts page. Both halves are optional: an alias alone is enough, a
// contact link alone shows the contact's name.
const contacts = ref<Contact[]>([])
const contactsByID = computed(() => new Map(contacts.value.map(item => [item.id, item])))
const contactOptions = computed(() => [
  { value: '', label: t('homesim.nmobile.noContact') },
  ...contacts.value.map(item => ({ value: item.id, label: item.display_name }))
])
const noteEditor = reactive({ open: false, address: '', alias: '', contactID: '', saving: false, error: '' })

const activePeer = ref('')
const chatWindow = ref<HTMLElement | null>(null)
const draftInput = ref<HTMLTextAreaElement | null>(null)

const filter = ref('')
// 'thread' addresses the selected conversation; 'new' exposes the address field
// so a first message can be sent without one existing yet.
const composeMode = ref<'thread' | 'new'>('thread')
// Below the drilldown band only one pane is on screen at a time.
const mobilePane = ref<'list' | 'thread'>('list')
let timer: ReturnType<typeof setInterval> | undefined


const grouped = computed(() => {
  const byPeer = new Map<string, ChatItem[]>()
  for (const message of state.messages) {
    const list = byPeer.get(message.peer) ?? []
    list.push(message)
    byPeer.set(message.peer, list)
  }
  for(const addr of [...drafts.keys(),...pins])if(!byPeer.has(addr))byPeer.set(addr,[])
  return [...byPeer.entries()]
    .map(([addr, items]) => ({
      addr,
      items: [...items].sort((a, b) => a.ts - b.ts)
    }))
    .sort((a, b) => (b.items.at(-1)?.ts ?? 0) - (a.items.at(-1)?.ts ?? 0))
})

const visibleThreads = computed(() => {
  const needle = filter.value.trim().toLowerCase()
  const rows=selectedTab.value==='recent'?[...grouped.value]:[...nknPeerNotes.keys()].map(addr=>({addr,items:grouped.value.find(g=>g.addr===addr)?.items??[]}))
  rows.sort((a,b)=>Number(pins.has(b.addr))-Number(pins.has(a.addr)))
  if (!needle) return rows
  return rows.filter(thread => (
    thread.addr.toLowerCase().includes(needle) ||
    displayName(thread.addr).toLowerCase().includes(needle) ||
    contactName(thread.addr).toLowerCase().includes(needle) ||
    thread.items.some(item => item.text.toLowerCase().includes(needle))
  ))
})

const activeThread = computed(() => grouped.value.find(g=>g.addr===activePeer.value)?.items??[])
const activeLabel=activePeer
watch(activePeer,()=>{pendingFile.value=undefined;preparing.value=false},{flush:'sync'})
const canSend=computed(()=>!preparing.value&&!!activePeer.value&&(!!state.draft.trim()||!!pendingFile.value)&&!state.sending&&!deleting.value&&!overflow.value&&activePeer.value!==me.value)

function shortAddress(addr: string): string {
  if (addr.length <= 24) return addr
  return `${addr.slice(0, 12)}…${addr.slice(-6)}`
}

// What a conversation is called: the alias wins, then the linked contact's
// name, and only then the raw address. An NKN address says nothing about who
// is on the other end, so the fallback is the last resort, not the default.
function contactName(addr: string): string {
  const id = nknPeerNotes.get(addr)?.contact_id
  return (id && contactsByID.value.get(id)?.display_name) || ''
}

function displayName(addr: string): string {
  return nknPeerNotes.get(addr)?.alias || contactName(addr) || shortAddress(addr)
}

// Shown under the name when the name is not itself the address.
function displaySubtitle(addr: string): string {
  const alias = nknPeerNotes.get(addr)?.alias
  const linked = contactName(addr)
  if (alias && linked) return linked
  return ''
}

function hasNote(addr: string): boolean {
  const note = nknPeerNotes.get(addr)
  return Boolean(note?.alias || note?.contact_id)
}

// A stable hue per address so a conversation keeps the same avatar colour.
function avatarHue(addr: string): number {
  let hash = 0
  for (let index = 0; index < addr.length; index += 1) {
    hash = (hash * 31 + addr.charCodeAt(index)) % 360
  }
  return hash
}

function initial(addr: string): string {
  const named = nknPeerNotes.get(addr)?.alias || contactName(addr)
  if (named) return named.trim()[0]?.toUpperCase() ?? '?'
  return (addr.replace(/^[^a-z0-9]+/i, '')[0] ?? '?').toUpperCase()
}

function formatTime(ts: number): string {
  return new Date(ts * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

function startOfDay(value: Date): number {
  return new Date(value.getFullYear(), value.getMonth(), value.getDate()).getTime()
}

// Day headings inside the thread, and the compact stamp used in the list.
function dayLabel(ts: number): string {
  const at = new Date(ts * 1000)
  const days = Math.round((startOfDay(new Date()) - startOfDay(at)) / 86_400_000)
  if (days <= 0) return t('homesim.nmobile.today')
  if (days === 1) return t('homesim.nmobile.yesterday')
  return at.toLocaleDateString([], { month: 'short', day: 'numeric' })
}

function listStamp(ts: number): string {
  const at = new Date(ts * 1000)
  const days = Math.round((startOfDay(new Date()) - startOfDay(at)) / 86_400_000)
  if (days <= 0) return formatTime(ts)
  if (days === 1) return t('homesim.nmobile.yesterday')
  return at.toLocaleDateString([], { month: 'numeric', day: 'numeric' })
}

function preview(items: ChatItem[]): string {
  const last = items.at(-1)
  if (!last) return ''
  return last.dir === 'out' ? `↗ ${last.text}` : last.text
}

// Consecutive messages from the same side within five minutes read as one turn:
// only the first keeps an avatar, the rest tighten up under it.
function startsTurn(items: ChatItem[], index: number): boolean {
  if (index === 0) return true
  const previous = items[index - 1]
  const current = items[index]
  if (!previous || !current) return true
  return previous.dir !== current.dir || current.ts - previous.ts > 300
}

function startsDay(items: ChatItem[], index: number): boolean {
  const previous = items[index - 1]
  const current = items[index]
  if (!previous || !current) return true
  return startOfDay(new Date(previous.ts * 1000)) !== startOfDay(new Date(current.ts * 1000))
}

function tickStatus(item: ChatItem): ChatStatus {
  if (item.dir !== 'out') return ''
  return item.status || 'sent'
}

function statusTitle(item: ChatItem): string {
  const status = tickStatus(item)
  if(status==='expired'||status==='unknown'||status==='queued')return mediaCopy.value[status]
  if (status === 'sending') return t('homesim.nmobile.statusSending')
  if (status === 'delivered') return t('homesim.nmobile.statusDelivered')
  return t('homesim.nmobile.statusSent')
}

function scrollToBottom(): void {
  void nextTick(() => {
    const box = chatWindow.value
    if (box) box.scrollTop = box.scrollHeight
  })
}

function resizeDraft(): void {
  const field = draftInput.value
  if (!field) return
  field.style.height = 'auto'
  field.style.height = `${Math.min(field.scrollHeight, 140)}px`
}

watch(() => state.draft, () => void nextTick(resizeDraft))
// Contacts are loaded once; they do not change often enough to poll.
async function loadContacts(): Promise<void> {
  try {
    const page = await gateway.listContacts({ limit: 200 })
    contacts.value = page.items
  } catch {
    // Without contacts the alias field still works on its own.
  }
}

function openNoteEditor(addr: string): void {
  const note = nknPeerNotes.get(addr)
  noteEditor.address = addr
  noteEditor.alias = note?.alias ?? ''
  noteEditor.contactID = note?.contact_id ?? ''
  noteEditor.error = ''
  noteEditor.open = true
  if (!contacts.value.length) void loadContacts()
}

async function saveNote(): Promise<void> {
  if (noteEditor.saving) return
  noteEditor.saving = true
  noteEditor.error = ''
  const address = noteEditor.address
  const alias = noteEditor.alias.trim()
  const contactID = noteEditor.contactID
  try {
    await saveNknPeerNote({ address, alias, contact_id: contactID })
    if(noteEditor.address===address)noteEditor.open = false
  } catch (reason) {
    noteEditor.error = reason instanceof Error ? reason.message : String(reason)
  } finally {
    noteEditor.saving = false
  }
}

const deleting = ref(false)

async function clearConversation(): Promise<void> {
  const addr = activeLabel.value
  if (!addr || deleting.value) return
  const confirmed = await requestConfirmation({
    title: t('homesim.nmobile.deleteConversation'),
    message: t('homesim.nmobile.confirmDelete'),
    confirmLabel: t('common.delete'),
    tone: 'danger'
  })
  if (!confirmed || state.sending || activePeer.value!==addr) return
  generation++
  deleting.value = true
  state.error = ''
  try {
    await clearNKNChatMessages(addr)
    state.messages = state.messages.filter(item => item.peer !== addr)
    drafts.delete(addr)
    unread.delete(addr)
    pins.delete(addr)
    revision=''
    if (activePeer.value === addr) {
      activePeer.value=''
      state.draft=''
      noteEditor.open=false
      mobilePane.value='list'
    }
  } catch (reason) {
    state.error = reason instanceof Error ? reason.message : String(reason)
  } finally {
    deleting.value = false
    void load(true)
  }
}

const words = computed(() => locale.value.startsWith('zh') ? chatCopy.zh : chatCopy.en)
const selectedTab = ref<'recent'|'saved'>('recent')
const {drafts,pins,unsaved,restore}=useChatDesk(activePeer,state)
const unread = reactive(new Map<string,number>())
const me = ref('')
const connected = ref(false)
const identity = ref<HTMLDialogElement>()
const qr = ref('')
const qrError = ref(false)
const finding = ref(false)
const query = ref('')
const cursor = ref(0)
const nearBottom = ref(true)
const peerInput = ref<HTMLInputElement>()
const notice = ref('')
const syncFailed = ref(false)
const sharing=ref(false)
const searchInput=ref<HTMLInputElement>()
const matches = computed(() => query.value.trim() ? activeThread.value.filter(m => m.text.toLowerCase().includes(query.value.toLowerCase().trim())) : [])
const highlight = computed(() => matches.value[cursor.value]?.localId)
const proposed = computed(() => state.peer.trim())
const peerError = computed(() => {
  const addr = proposed.value
  if (!addr) return ''
  if (addr === me.value) return words.value.self
  if (!/^[^\s]+[.][a-f0-9]{64}$/i.test(addr) || bytes(addr)>200) return words.value.invalid
  return ''
})
const length = computed(() => bytes(state.draft.trim()))
const overflow = computed(() => length.value > 2000 || bytes(JSON.stringify(state.draft.trim()).replace(/[<>&\u2028\u2029]/g, '\\u0000')) > 4000)
function bytes(text:string){return new TextEncoder().encode(text).length}
let revision = ''
let generation = 0
let netRequest = 0
let counter = 0
let seq = 0
let toastTimer: ReturnType<typeof setTimeout> | undefined
function toast(text:string){
  notice.value=text
  clearTimeout(toastTimer)
  toastTimer=setTimeout(()=>{notice.value=''},2500)
}
async function copy(text:string){
  try {await navigator.clipboard.writeText(text); toast(words.value.edited)}
  catch {toast(words.value.failCopy)}
}
async function network(){
  const token=++netRequest
  try{
    const data=await getNKNSettings()
    if(token!==netRequest)return
    me.value=fixtureMode?'demo.'+'a350'.repeat(16):data.status.address||''
    connected.value=fixtureMode||data.status.state==='connected'
  }catch{ if(token===netRequest){connected.value=false;me.value=''} }
}
watch([me,()=>sharing.value],async ([addr,show])=>{
  qr.value=''
  qrError.value=false
  if(!addr||!show)return
  try {
    const lib=await import('qrcode')
    const result=await lib.default.toDataURL(addr,{margin:3,width:300,errorCorrectionLevel:'M'})
    if(addr===me.value)qr.value=result
  }catch{qrError.value=true}
})
function share(){sharing.value=true;identity.value?.showModal();void network()}
function resetView(){
  finding.value=false
  query.value=''
  nearBottom.value=true
  noteEditor.open=false
  state.error=''
  mobilePane.value='thread'
}
function openThread(addr:string){
  if(!addr)return
  if(activePeer.value){if(state.draft)drafts.set(activePeer.value,state.draft);else drafts.delete(activePeer.value)}
  resetView()
  activePeer.value=addr
  composeMode.value='thread'
  state.draft=drafts.get(addr)||''
  unread.delete(addr)
  scrollToBottom()
  void nextTick(resizeDraft)
}
function startNewConversation(){
  if(activePeer.value){if(state.draft)drafts.set(activePeer.value,state.draft);else drafts.delete(activePeer.value)}
  resetView()
  composeMode.value='new'
  activePeer.value=''
  state.peer=''
  state.draft=''
  void nextTick(()=>peerInput.value?.focus())
}
function enter(){
  if(!proposed.value||peerError.value)return
  openThread(proposed.value)
  void nextTick(()=>draftInput.value?.focus())
}
function onScroll(){
  const box=chatWindow.value
  if(!box)return
  nearBottom.value=box.scrollHeight-box.scrollTop-box.clientHeight<55
  if(nearBottom.value && !document.hidden && mobilePane.value==='thread' && !finding.value)unread.delete(activePeer.value)
}
function navigate(offset:number){
  const count=matches.value.length
  if(!count)return
  cursor.value=(cursor.value+offset+count)%count
  void nextTick(()=>chatWindow.value?.querySelector('.is-match')?.scrollIntoView({block:'center'}))
}
watch(query,()=>{cursor.value=0;navigate(0)})
function toggleSearch(){
  finding.value=!finding.value
  query.value=''
  if(finding.value)void nextTick(()=>searchInput.value?.focus())
}
function quote(item:ChatItem){
  state.draft='> '+Array.from(item.text).slice(0,180).join('').replace(/\s+/g,' ')+(item.text.length>180?'…':'')+'\n'+state.draft
  draftInput.value?.focus()
}
function recover(item:ChatItem){
  if(state.draft)return
  state.draft=item.text
  state.messages=state.messages.filter(m=>m.localId!==item.localId)
  draftInput.value?.focus()
}
function sendKey(e:KeyboardEvent){
  if(e.isComposing||e.keyCode===229)return
  e.preventDefault()
  void send()
}
async function load(force=false){
  if(state.loading||state.sending||deleting.value)return
  state.loading=true
  const token=generation
  try{
    const data=await getChatSnapshot(force?'':revision)
    if(token!==generation)return
    syncFailed.value=false
    if(data.unchanged)return
    const previous=new Set(state.messages.map(m=>m.localId))
    const keep=state.messages.filter(m=>m.failed)
    const items:ChatItem[]=data.messages.map((m,i)=>({...m,status:m.status||'',localId:JSON.stringify([m.peer,m.dir,m.id||[m.ts,m.text,i]])}))
    let follow=false
    if(state.loaded){
      for(const m of items){
        if(m.dir!=='in'||previous.has(m.localId))continue
        if(m.peer===activePeer.value && mobilePane.value==='thread' && !document.hidden && nearBottom.value && !finding.value)follow=true
        else unread.set(m.peer,(unread.get(m.peer)||0)+1)
      }
    }else follow=true
    state.messages=[...items,...keep]
    revision=data.revision
    state.loaded=true
    if(follow)scrollToBottom()
  }catch{if(token===generation)syncFailed.value=true}
  finally{
    state.loading=false
    if(token!==generation)void load(true)
  }
}
function peerErrorForTarget(){
  if(!/^[^\s]+[.][a-f0-9]{64}$/i.test(activePeer.value)||bytes(activePeer.value)>200){
    toast(words.value.invalid)
    return true
  }
  return false
}
async function send(){
  if(!canSend.value||peerErrorForTarget())return
  const target=activePeer.value
  const file=pendingFile.value
  const text=state.draft.trim()||file?.name||''
  generation++
  finding.value=false
  query.value=''
  state.sending=true
  state.error=''
  const localId='pending-'+(++seq)
  state.messages.push({localId,peer:target,text,dir:'out',ts:Math.floor(Date.now()/1000),status:'sending'})
  state.draft=''
  drafts.delete(target)
  scrollToBottom()
  try {
    const receipt=await sendNKNChatMessage(target,text,file)
    if(target===activePeer.value)pendingFile.value=undefined
    const bubble=state.messages.find(m=>m.localId===localId)
    if(bubble){
      bubble.ts=receipt.ts??bubble.ts
      bubble.id=receipt.id
      bubble.status=receipt.status||'sent'
    }
    revision=''
  }catch{
    const bubble=state.messages.find(m=>m.localId===localId)
    if(bubble){bubble.failed=true;bubble.status=''}
  }finally{state.sending=false;void load()}
}
function refresh(){void restore();void load(true);void network();void loadNknPeerNotes({force:true});void loadContacts()}
function visible(){if(!document.hidden){onScroll();void load();void network()}}
function fromLink(){
  const addr=typeof route.query.peer==='string'?route.query.peer.trim():''
  if(addr){state.peer=addr;if(!peerError.value)openThread(addr);else{startNewConversation();state.peer=addr}}
}
watch(()=>route.query.peer,fromLink)
watch([chatJump, () => state.loaded, account, () => state.messages], ([jump, loaded, current]) => {
  if (!jump) return
  if (!current || jump.scope !== current) { chatJump.value = null; return }
  if (!loaded) return
  if (!jump.peer) {
    const msg=state.messages.find(m=>m.dir==='in' && m.notice_id===jump.id)
    if (!msg) return
    chatJump.value=null
    openThread(msg.peer)
    void nextTick(()=>Array.from(chatWindow.value?.querySelectorAll<HTMLElement>('[data-notice]')??[])
      .find(el=>el.dataset.notice===jump.id)?.scrollIntoView?.({block:'center'}))
    return
  }
  chatJump.value = null
  openThread(jump.peer)
  finding.value = true
  query.value = jump.term
  void nextTick(() => {
    const index = matches.value.findIndex(m => jump.id ? m.id === jump.id : m.ts * 1000 === jump.at)
    if (index >= 0) { cursor.value = index; navigate(0) }
  })
}, { immediate: true })
onMounted(()=>{
  fromLink()
  refresh()
  timer=setInterval(()=>{if(!document.hidden){void load();if(++counter%5===0)void network()}},5000)
  document.addEventListener('visibilitychange',visible)
  window.addEventListener('online',refresh)
})
onBeforeUnmount(()=>{
  clearInterval(timer)
  clearTimeout(toastTimer)
  document.removeEventListener('visibilitychange',visible)
  window.removeEventListener('online',refresh)
})

</script>

<template>
 <PageContentFrame mode="dashboard">
  <div class="nmo" :data-pane="mobilePane">
   <header class="nmo__head">
    <div class="brand"><span class="logo"><MessagesSquare :size="24"/></span><div><h1>nMobile</h1><small><i :class="{online:connected}"></i>{{ words.subtitle }} · {{connected?words.online:words.offline}}</small></div></div>
    <div class="tools">
     <button class="icon" :title="words.refresh" :aria-label="words.refresh" @click="refresh"><RefreshCw :size="16"/></button>
     <button class="soft" @click="share"><QrCode :size="16"/>{{words.mine}}</button>
     <button class="main" @click="startNewConversation"><SquarePen :size="16"/>{{words.start}}</button>
    </div>
   </header>
   <p v-if="state.error||syncFailed||unsaved" class="field-error" role="alert">{{state.error||(syncFailed?words.unavailable:words.unsaved)}}</p>
   <div class="nmo__panes">
    <section class="nmo__list" :aria-label="words.recent">
     <div class="tabs">
      <button :class="{selected:selectedTab==='recent'}" @click="selectedTab='recent'"><MessagesSquare :size="16"/>{{words.recent}}<b>{{grouped.length}}</b></button>
      <button :class="{selected:selectedTab==='saved'}" @click="selectedTab='saved'"><ContactRound :size="16"/>{{words.saved}}<b>{{nknPeerNotes.size}}</b></button>
     </div>
     <div class="nmo__list-head">
      <label class="nmo__search"><Search :size="16"/><input id="nmobile-filter" v-model="filter" type="search" :placeholder="words.search" :aria-label="words.search"/></label>
     </div>
     <ul class="nmo__threads">
      <li v-for="th in visibleThreads" :key="th.addr">
       <button class="nmo__thread" :class="{'is-active':activePeer===th.addr}" :title="th.addr" @click="openThread(th.addr)">
        <span class="nmo__avatar" :style="{'--hue':avatarHue(th.addr)}">{{initial(th.addr)}}</span>
        <span class="nmo__thread-body">
         <span class="nmo__thread-top"><strong>{{displayName(th.addr)}}</strong><Pin v-if="pins.has(th.addr)" :size="12"/><time v-if="th.items.length">{{listStamp(th.items.at(-1)?.ts??0)}}</time></span>
         <span class="nmo__thread-preview"><em v-if="drafts.get(th.addr)&&activePeer!==th.addr">{{words.draft}} · </em>{{selectedTab==='saved'?shortAddress(th.addr):th.items.at(-1)?.failed?words.failed:preview(th.items)||shortAddress(th.addr)}}</span>
        </span>
        <b class="badge" v-if="unread.get(th.addr)">{{unread.get(th.addr)}}</b>
       </button>
      </li>
      <li v-if="!visibleThreads.length" class="empty-list">
       <ContactRound v-if="selectedTab==='saved'" :size="24"/><MessagesSquare v-else :size="24"/>
       <strong>{{!state.loaded&&state.loading?words.loading:filter.trim()?t('homesim.nmobile.noMatches'):selectedTab==='saved'?words.emptyPeers:words.empty}}</strong>
       <button v-if="!filter.trim()" class="link" @click="startNewConversation"><Plus :size="14"/>{{words.start}}</button>
      </li>
     </ul>
     <button class="self" @click="share">
      <span class="mini"><Fingerprint :size="20"/></span><span><strong>{{words.mine}}</strong><small>{{me?shortAddress(me):words.offline}}</small></span><QrCode :size="18"/>
     </button>
    </section>
    <section class="nmo__thread-pane">
     <div v-if="!activePeer" class="landing">
      <button class="nmo__back" :aria-label="t('homesim.nmobile.backToList')" @click="mobilePane='list'"><ArrowLeft :size="17"/></button>
      <div class="art" aria-hidden="true">
       <svg viewBox="0 0 320 172" fill="none">
        <defs>
         <linearGradient id="cyanChat" x1="0" x2="1" y1="0" y2="1"><stop stop-color="#80f1fa"/><stop offset="1" stop-color="#2690fd"/></linearGradient>
         <linearGradient id="blueChat" x1="0" x2="1" y1="1" y2="0"><stop stop-color="#384bc9"/><stop offset="1" stop-color="#a39aff"/></linearGradient>
        </defs>
        <g stroke="currentColor"><ellipse cx="160" cy="86" rx="143" ry="45" transform="rotate(-16 160 86)" opacity=".4"/><ellipse cx="160" cy="86" rx="125" ry="65" transform="rotate(20 160 86)" opacity=".25" stroke-dasharray="3 6"/></g>
        <circle cx="52" cy="134" r="4" fill="#61e9fb"/><circle cx="285" cy="29" r="4" fill="#91a1ff"/>
        <path d="M68 35v18M59 44h18M251 121v12M245 127h12" stroke="currentColor" stroke-linecap="round" stroke-width="2"/>
        <g transform="rotate(10 193 73)"><path d="M173 30h43q23 0 23 23v24q0 18-13 21l-1 17-21-16h-31q-23 0-23-23V53q0-23 23-23Z" fill="url(#blueChat)" stroke="#c6caff"/><path d="M179 54h36m-26 12h26" stroke="white" stroke-width="5" stroke-linecap="round"/></g>
        <g transform="rotate(-9 136 95)"><path d="M111 57h51q25 0 25 25v23q0 25-25 25h-30l-26 17v-18q-20-4-20-25V82q0-25 25-25Z" fill="url(#cyanChat)" stroke="#d4f9ff"/><g fill="white"><circle cx="116" cy="94" r="5"/><circle cx="136" cy="94" r="5"/><circle cx="156" cy="94" r="5"/></g></g>
       </svg>
      </div>
      <h2>{{composeMode==='new'?words.start:words.welcome}}</h2>
      <p>{{words.welcomeHint}}</p>
      <form class="start" @submit.prevent="enter">
       <AtSign :size="18"/><input ref="peerInput" id="nmobile-peer" v-model="state.peer" :placeholder="words.placeholder" :aria-label="words.placeholder" autocomplete="off" spellcheck="false"/>
       <button class="main" :disabled="!!peerError||!proposed" :aria-label="words.next"><span>{{words.next}}</span><ArrowRight :size="16"/></button>
      </form>
      <p v-if="peerError" class="field-error">{{peerError}}</p>
      <button v-if="me" class="link" @click="copy(me)"><Copy :size="14"/>{{words.copy}} · {{shortAddress(me)}}</button>
      <div class="privacy"><span><ShieldCheck :size="15"/>{{words.secure}}</span><span><HardDrive :size="15"/>{{words.local}}</span></div>
     </div>
     <template v-else>
      <header class="nmo__bar">
       <button class="nmo__back" :aria-label="t('homesim.nmobile.backToList')" @click="mobilePane='list'"><ArrowLeft :size="16"/></button>
       <span class="nmo__avatar" :style="{'--hue':avatarHue(activePeer)}">{{initial(activePeer)}}</span>
       <span class="nmo__bar-peer"><strong>{{displayName(activePeer)}}</strong><small :title="activePeer">{{displaySubtitle(activePeer)||(hasNote(activePeer)?shortAddress(activePeer):words.secure)}}</small></span>
       <button class="icon" :title="words.find" :aria-label="words.find" @click="toggleSearch"><Search :size="16"/></button>
       <button class="icon" :title="words.copy" :aria-label="words.copy" @click="copy(activePeer)"><Copy :size="16"/></button>
       <button class="icon" :class="{lit:pins.has(activePeer)}" :title="pins.has(activePeer)?words.unpin:words.pin" :aria-label="pins.has(activePeer)?words.unpin:words.pin" @click="pins.has(activePeer)?pins.delete(activePeer):pins.add(activePeer)"><Pin :size="16"/></button>
       <button class="icon" :class="{lit:hasNote(activePeer)}" :title="t('homesim.nmobile.editNote')" :aria-label="t('homesim.nmobile.editNote')" @click="noteEditor.open?noteEditor.open=false:openNoteEditor(activePeer)"><UserRoundPen :size="16"/></button>
       <button class="icon danger" :disabled="deleting||state.sending" :title="t('homesim.nmobile.deleteConversation')" :aria-label="t('homesim.nmobile.deleteConversation')" @click="clearConversation"><Trash2 :size="16"/></button>
      </header>
      <div v-if="finding" class="find">
       <input ref="searchInput" type="search" v-model="query" :placeholder="words.find+' · '+words.history" :aria-label="words.find" @keydown.enter="navigate(1)" @keydown.esc="toggleSearch"/>
       <span>{{matches.length?cursor+1:0}} / {{matches.length}}</span>
       <button class="icon" :aria-label="words.prev" @click="navigate(-1)"><ChevronUp :size="15"/></button>
       <button class="icon" :aria-label="words.after" @click="navigate(1)"><ChevronDown :size="15"/></button>
       <button class="icon" :aria-label="words.close" @click="toggleSearch"><X :size="15"/></button>
      </div>
      <form v-if="noteEditor.open" class="nmo__note" @submit.prevent="saveNote">
            <div class="nmo__note-fields">
              <label class="nmo__note-field">
                <span>{{ t('homesim.nmobile.aliasLabel') }}</span>
                <input
                  id="nmobile-alias"
                  v-model="noteEditor.alias"
                  class="nmo__control"
                  type="text"
                  maxlength="64"
                  :placeholder="t('homesim.nmobile.aliasPlaceholder')"
                >
              </label>
              <div class="nmo__note-field">
                <span>{{ t('homesim.nmobile.linkContact') }}</span>
                <SelectControl
                  v-model="noteEditor.contactID"
                  :label="t('homesim.nmobile.linkContact')"
                  :options="contactOptions"
                  :placeholder="t('homesim.nmobile.noContact')"
                />
              </div>
            </div>
            <p class="nmo__note-hint">{{ t('homesim.nmobile.noteHint') }}</p>
            <p v-if="noteEditor.error" class="field-error">{{ noteEditor.error }}</p>
            <div class="nmo__note-actions">
              <button class="secondary-button" type="button" @click="noteEditor.open = false">
                {{ t('common.cancel') }}
              </button>
              <button class="primary-button" type="submit" :disabled="noteEditor.saving">
                {{ t('common.save') }}
              </button>
            </div>
          </form>

          
      <div ref="chatWindow" class="nmo__window" @scroll="onScroll">
       <p v-if="!activeThread.length" class="first">{{words.ready}}</p>
       <template v-for="(item,index) in activeThread" :key="item.localId">
        <div v-if="startsDay(activeThread,index)" class="nmo__day"><span>{{dayLabel(item.ts)}}</span></div>
        <div class="nmo__row" :data-notice="item.notice_id" :class="['is-'+item.dir,{'is-match':highlight===item.localId,'is-turn':startsTurn(activeThread,index)}]">
         <span v-if="item.dir==='in'" class="nmo__avatar nmo__avatar--sm" :class="{'is-hidden':!startsTurn(activeThread,index)}" :style="{'--hue':avatarHue(item.peer)}">{{initial(item.peer)}}</span>
         <div class="nmo__msg">
          <span v-if="item.file?.name!==item.text" class="nmo__bubble">{{item.text}}</span>
          <NMobileAttachment v-if="item.file" :file="item.file" :key="item.file.ref"/>
          <div class="nmo__meta">
           <time>{{formatTime(item.ts)}}</time>
           <span v-if="item.failed" class="problem">{{words.failed}}</span>
           <span v-else-if="item.dir==='out'" class="nmo__ticks" :title="statusTitle(item)" :aria-label="statusTitle(item)">
            <small v-if="item.status==='queued'||item.status==='unknown'||item.status==='expired'">{{statusTitle(item)}}</small><Clock v-else-if="item.status==='sending'" :size="14"/><CheckCheck v-else-if="item.status==='delivered'" class="is-delivered" :size="15"/><Check v-else :size="14"/>
           </span>
           <button :aria-label="words.copyText" :title="words.copyText" @click="copy(item.text)"><Copy :size="13"/></button>
           <button :aria-label="words.quote" :title="words.quote" @click="quote(item)"><Reply :size="14"/></button>
          </div>
          <small class="problem" v-if="item.failed">{{words.warn}} <button class="link" :disabled="!!state.draft" @click="recover(item)">{{words.recover}}</button></small>
         </div>
        </div>
       </template>
      </div>
      <button v-if="!nearBottom||unread.get(activePeer)" class="jump soft" @click="scrollToBottom();unread.delete(activePeer)"><ArrowDown :size="14"/>{{unread.get(activePeer)?unread.get(activePeer)+' '+words.newMsg:words.latest}}</button>
      <div class="nmo__compose">
       <div class="nmo__compose-row">
        <textarea id="nmobile-draft" ref="draftInput" v-model="state.draft" class="nmo__control nmo__draft" rows="2" :placeholder="t('homesim.nmobile.messagePlaceholder')" :aria-label="t('homesim.nmobile.messagePlaceholder')" @keydown.enter.exact="sendKey"/>
        <button class="main" :disabled="!canSend" @click="send"><Send :size="16"/>{{t('homesim.nmobile.send')}}</button>
       </div>
       <NMobileAttachment v-if="!fixtureMode" :key="activePeer" :pending="pendingFile" :disabled="state.sending||deleting" @preparing="preparing=$event" @select="pendingFile=$event"/>
       <div class="hint" :title="mediaCopy.hint"><small>{{overflow?words.tooLong:t('homesim.nmobile.composerHint')}}</small><small :class="{problem:overflow}">{{length}} / 2000 {{words.bytes}}</small></div>
      </div>
     </template>
    </section>
   </div>
   <dialog ref="identity" class="identity" @close="sharing=false" @click.self="identity?.close()">
    <section>
     <button class="icon close" :aria-label="words.close" @click="identity?.close()"><X :size="18"/></button>
     <h2>{{words.mine}}</h2>
     <template v-if="me">
      <p>{{words.sharing}}</p>
      <img v-if="qr" :src="qr" width="206" height="206" :alt="words.mine"/>
      <small v-else>{{qrError?words.qrFail:words.loading}}</small>
      <code>{{me}}</code>
      <button class="main" @click="copy(me)"><Copy :size="16"/>{{words.copy}}</button>
     </template>
     <p v-else>{{words.noAddress}}</p>
     <small role="status">{{notice}}</small>
    </section>
   </dialog>
   <span class="toast" role="status" v-if="notice&&!sharing">{{notice}}</span>
  </div>
 </PageContentFrame>
</template>

<style scoped>
.nmo { display: grid; gap: 14px; min-height: 0; }
.nmo__head h1 { font-size: 20px; }
.nmo__head p { margin-top: 4px; max-width: 70ch; color: var(--muted); font-size: 13px; line-height: 1.6; }
.nmo__error { margin: 0; }

/* Two panes on the workspace, one at a time below the drilldown band. */
.nmo__panes {
  display: grid;
  grid-template-columns: minmax(0, 280px) minmax(0, 1fr);
  min-height: 0;
  height: clamp(420px, 62vh, 640px);
  overflow: hidden;
  background: var(--surface-subtle);
  border: 1px solid var(--border);
  border-radius: var(--radius-surface);
  box-shadow: var(--elevation-card, none);
}

/* ---- conversation list ---- */
.nmo__list {
  display: flex;
  min-width: 0;
  min-height: 0;
  flex-direction: column;
  border-right: 1px solid var(--border);
}

.nmo__list-head {
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 12px;
  border-bottom: 1px solid var(--border);
}

.nmo__search {
  display: flex;
  min-width: 0;
  flex: 1 1 auto;
  align-items: center;
  gap: 8px;
  height: 36px;
  padding: 0 11px;
  color: var(--faint);
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-control);
}

.nmo__search input {
  min-width: 0;
  flex: 1 1 auto;
  color: var(--text);
  background: none;
  border: 0;
  font: inherit;
  font-size: 13px;
  outline: none;
}

.nmo__new {
  display: grid;
  width: 36px;
  height: 36px;
  flex: none;
  place-items: center;
  color: var(--on-accent);
  background: var(--accent);
  border: 0;
  border-radius: var(--radius-control);
  cursor: pointer;
}

.nmo__threads { display: block; overflow-y: auto; flex: 1 1 auto; margin: 0; padding: 6px; list-style: none; }

.nmo__thread {
  display: flex;
  width: 100%;
  gap: 10px;
  align-items: center;
  padding: 10px;
  color: inherit;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-control);
  cursor: pointer;
  transition: background var(--motion-base) var(--ease-standard);
}

.nmo__thread:hover { background: var(--surface-hover); }

.nmo__thread.is-active {
  background: var(--surface-selected);
  border-color: var(--accent-border);
}

.nmo__thread-body { display: grid; min-width: 0; flex: 1 1 auto; gap: 3px; }
.nmo__thread-top { display: flex; gap: 8px; align-items: baseline; justify-content: space-between; }
.nmo__thread-top strong { overflow: hidden; font-size: 13px; text-overflow: ellipsis; white-space: nowrap; }
.nmo__thread-top time { flex: none; color: var(--faint); font-size: 10.5px; font-variant-numeric: tabular-nums; }

.nmo__thread-preview {
  overflow: hidden;
  color: var(--muted);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nmo__list-empty { padding: 26px 16px; color: var(--muted); font-size: 12.5px; line-height: 1.6; text-align: center; }

/* ---- avatars ---- */
.nmo__avatar {
  display: grid;
  width: 36px;
  height: 36px;
  flex: none;
  place-items: center;
  color: hsl(var(--hue, 190) 70% 82%);
  font-size: 14px;
  font-weight: 700;
  background: hsl(var(--hue, 190) 45% 22%);
  border-radius: var(--radius-control);
}

.nmo__avatar--sm { width: 26px; height: 26px; font-size: 11px; border-radius: var(--radius-md); }
.nmo__avatar--sm.is-hidden { visibility: hidden; }

/* ---- thread pane ---- */
/* min-height:0 is what lets the message window scroll instead of stretching the
   pane past the card and clipping the composer under its bottom edge. */
.nmo__thread-pane { display: flex; min-width: 0; min-height: 0; flex-direction: column; }

.nmo__bar {
  display: flex;
  flex: 0 0 auto;
  gap: 10px;
  align-items: center;
  padding: 10px 14px;
  background: var(--surface);
  border-bottom: 1px solid var(--border);
}

.nmo__bar-peer { display: grid; min-width: 0; flex: 1 1 auto; gap: 2px; }
.nmo__bar-peer strong { font-size: 13.5px; }
.nmo__bar-peer small { overflow: hidden; color: var(--muted); font-size: 10.5px; text-overflow: ellipsis; white-space: nowrap; }

.nmo__back { display: none; }

/* Every text control on this page: same fill, border and radius as the shared
   .field inputs elsewhere in the app. */
.nmo__control {
  width: 100%;
  min-height: 40px;
  padding: 8px 10px;
  color: var(--text);
  font: inherit;
  background: var(--surface);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
}

.nmo__control:focus-visible { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }

/* ---- naming panel ---- */
.nmo__note {
  display: grid;
  flex: 0 0 auto;
  gap: 10px;
  padding: 14px;
  background: var(--surface);
  border-bottom: 1px solid var(--border);
}

.nmo__note-fields { display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
.nmo__note-field { display: flex; flex-direction: column; gap: 6px; color: var(--muted); font-size: 12px; }
.nmo__note-hint { color: var(--faint); font-size: 11.5px; line-height: 1.6; }
.nmo__note-actions { display: flex; gap: 8px; justify-content: flex-end; }

.nmo__bar-action.is-set { color: var(--accent); border-color: var(--accent-border, var(--border)); }

/* ---- messages ---- */
.nmo__window {
  display: flex;
  min-height: 0;
  flex: 1 1 auto;
  flex-direction: column;
  gap: 3px;
  padding: 16px 18px;
  overflow-y: auto;
}

/* A short thread rests just above the composer instead of floating at the top
   of an empty pane. `margin-block-start: auto` on the first child does that
   without the flex-end alignment bug that makes overflowing content
   unreachable. */
.nmo__window > :first-child { margin-block-start: auto; }

.nmo__day { display: flex; align-items: center; justify-content: center; margin: 12px 0 8px; }
.nmo__day span {
  padding: 3px 12px;
  color: var(--faint);
  font-size: 11px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-pill);
}

.nmo__row { display: flex; gap: 8px; align-items: flex-start; }
.nmo__row.is-turn { margin-top: 10px; }
.nmo__row.is-out { flex-direction: row-reverse; }

.nmo__msg { display: flex; max-width: min(74%, 460px); flex-direction: column; gap: 3px; }
.nmo__row.is-out .nmo__msg { align-items: flex-end; }
.nmo__row.is-in .nmo__msg { align-items: flex-start; }

.nmo__bubble {
  padding: 9px 13px;
  font-size: 13.5px;
  line-height: 1.5;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  border-radius: var(--radius-control);
}

.nmo__row.is-in .nmo__bubble {
  color: var(--text);
  background: var(--surface);
  border: 1px solid var(--border);
}

.nmo__row.is-in.is-turn .nmo__bubble { border-top-left-radius: var(--radius-xs); }

.nmo__row.is-out .nmo__bubble {
  color: #fff;
  background: linear-gradient(135deg, var(--hs-gradient-start, var(--accent)), var(--hs-gradient-end, var(--accent)));
}

.nmo__row.is-out.is-turn .nmo__bubble { border-top-right-radius: var(--radius-xs); }

.nmo__meta { display: inline-flex; gap: 5px; align-items: center; color: var(--faint); font-size: 10.5px; }
.nmo__meta time { font-variant-numeric: tabular-nums; }
.nmo__ticks { display: inline-flex; align-items: center; }
.nmo__ticks .is-delivered { color: var(--success); }

/* ---- composer ---- */
.nmo__compose {
  display: grid;
  flex: 0 0 auto;
  gap: 8px;
  padding: 12px 14px;
  background: var(--surface);
  border-top: 1px solid var(--border);
}

.nmo__compose-row { display: flex; gap: 8px; align-items: flex-end; }
.nmo__draft { min-height: 42px; max-height: 140px; flex: 1 1 auto; resize: none; }
.nmo__hint { color: var(--faint); font-size: 11px; }

.nmo__send {
  display: inline-flex;
  min-width: 46px;
  min-height: 42px;
  align-items: center;
  justify-content: center;
  padding: 0;
}

/* Drilldown band: one pane at a time, with a back control in the thread bar. */
@media (max-width: 860px) {
  /* Short enough that the composer and its hint clear the bottom navigation
     without the page having to be scrolled to reach them. */
  .nmo__panes { grid-template-columns: minmax(0, 1fr); height: clamp(360px, 58dvh, 560px); }
  .nmo__list { border-right: 0; }
  .nmo[data-pane="thread"] .nmo__list { display: none; }
  .nmo[data-pane="list"] .nmo__thread-pane { display: none; }
  .nmo__back { display: grid; width: 32px; height: 32px; flex: none; place-items: center; color: var(--muted); background: transparent; border: 1px solid var(--border); border-radius: var(--radius-control); cursor: pointer; }
  .nmo__msg { max-width: 82%; }
  .nmo__note-fields { grid-template-columns: minmax(0, 1fr); }
}

.nmo{padding:clamp(10px,2vh,24px) 0;max-width:1260px;margin:auto;gap:20px}
.nmo__head,.tools,.brand,.tabs,.self,.privacy,.find,.start,.hint,.nmo__meta button{display:flex;align-items:center;gap:10px}
.nmo__head,.hint{justify-content:space-between}
.nmo__head h1{font-size:23px;letter-spacing:-.6px;line-height:1.3}
.brand small,.self small,.hint,.find,.identity p,.first,.privacy,.empty-list{font-size:12px;color:var(--muted)}
.brand i{display:inline-block;width:6px;height:6px;background:var(--muted);border-radius:50%;margin-right:6px;vertical-align:middle}
.brand i.online{background:#30dbac;box-shadow:0 0 8px #30dbac77}
.logo,.mini{display:grid;place-items:center;border-radius:14px;width:45px;height:45px;color:#fff;background:linear-gradient(140deg,#21ccde,#337cf1 62%,#7467ef);box-shadow:inset 0 1px 1px #ffffff60,0 6px 22px #2582fa24}
.nmo button{font:inherit;cursor:pointer;color:inherit;background:none;border:0}
.nmo button:disabled{opacity:.48;cursor:not-allowed}
.nmo button:focus-visible,.nmo input:focus-visible{outline:2px solid var(--accent);outline-offset:1px}
.nmo .soft,.nmo .main,.nmo .icon,.nmo .link,.tabs button,.privacy span{display:inline-flex;align-items:center;justify-content:center;gap:7px;white-space:nowrap;font-size:13px;font-weight:550}
.nmo .main,.nmo .soft,.nmo .icon{border-radius:11px;padding:0 15px;min-height:38px}
.nmo .main{background:linear-gradient(110deg,#097cda,#4954dc);box-shadow:inset 0 1px #ffffff30,0 4px 16px #216cf329;color:white}
.nmo .soft{background:var(--surface);border:1px solid var(--border-strong)}
.nmo .icon{padding:0;width:32px;min-height:32px;color:var(--muted);flex-shrink:0}
.nmo .icon:hover,.nmo .icon.lit,.nmo .soft:hover,.nmo .link,.nmo__meta button:hover{color:var(--accent)}
.nmo .icon:hover,.nmo .icon.lit{background:var(--accent-soft)}
.nmo .main:hover:not(:disabled){filter:brightness(1.12)}
.nmo .danger:hover,.nmo .problem{color:var(--danger)}
.nmo__panes{height:clamp(480px,calc(100dvh - 232px),810px);grid-template-columns:minmax(280px,28%) minmax(0,1fr);border-radius:20px;background:var(--surface-subtle)}
.nmo__list{background:var(--surface);overflow:hidden}
.tabs{padding:12px 14px 0;gap:14px;border-bottom:1px solid var(--border)}
.tabs button{flex:1;color:var(--muted);height:42px;border-bottom:2px solid transparent;border-radius:0}
.tabs button.selected{color:var(--accent);border-color:currentColor}
.tabs b,.badge{background:var(--accent-soft);font-size:11px;padding:2px 6px;border-radius:12px}
.badge{background:var(--accent);color:var(--on-accent)}
.nmo__list-head{border:none;padding:14px 14px 6px}
.nmo__search{background:var(--surface-subtle);height:40px;border-radius:11px}
.nmo__search input,.start input,.find input{min-width:0;flex:1;border:0!important;background:transparent!important;outline:none!important;color:var(--text);box-shadow:none!important;font-size:13px;padding:0}
:is(.start,.nmo__search,.find):focus-within{border-color:var(--accent);box-shadow:0 0 0 3px var(--accent-soft)}
.nmo__thread-body{overflow:hidden;grid-template-columns:minmax(0,1fr)}
.nmo .nmo__thread{border-radius:12px;border:1px solid transparent}
.nmo .nmo__thread.is-active,.nmo .nmo__thread:hover{background:var(--accent-soft)}
.nmo__thread-top strong,.nmo__bar-peer strong{min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.nmo__thread-top time{margin-left:auto}
.nmo__thread-preview em{color:var(--accent);font-style:normal}
.empty-list{margin:clamp(36px,9vh,100px) auto;display:grid;justify-items:center;gap:12px;text-align:center;max-width:220px;line-height:1.6}
.empty-list svg{color:var(--accent)}
.nmo .self{border-top:1px solid var(--border);padding:16px;text-align:left;font-size:13px;min-width:0}
.mini{width:36px;height:36px;border-radius:11px;background:var(--accent-soft);color:var(--accent);box-shadow:none}
.self small{display:block;font:11px monospace;margin-top:4px}
.self>svg{margin-left:auto;color:var(--muted)}
.nmo__thread-pane{position:relative;background:radial-gradient(ellipse at 48% 24%,#328bff0e,transparent 68%)}
.landing{position:relative;display:flex;align-items:center;justify-content:center;flex-direction:column;padding:22px;text-align:center;flex:1;min-height:0;overflow:auto;isolation:isolate;background:radial-gradient(ellipse at 50% 33%,#368bfa1c,transparent 60%)}
.landing:before{content:"";position:absolute;inset:0;background:radial-gradient(circle,var(--accent) .85px,transparent 1px) center/20px 20px;mask-image:radial-gradient(ellipse at 50% 36%,black,transparent 71%);opacity:.19;z-index:-1}
.art{width:min(78%,340px);color:#57b7f0;filter:drop-shadow(0 12px 19px #2675fa38);margin:0 auto 14px}
.art svg{width:100%;height:auto}
.landing h2,.identity h2{font-size:clamp(20px,2vw,26px);font-weight:700;letter-spacing:-.03em}
.landing p{font-size:14px;line-height:1.7;color:var(--muted);margin:10px 0 0}
.start{max-width:490px;width:100%;padding:7px 7px 7px 16px;background:var(--surface);border:1px solid var(--border-strong);border-radius:16px;margin:26px 0 12px;box-shadow:0 8px 24px #06173511;color:var(--muted)}
.nmo .link{padding:6px}
.landing p.field-error{color:var(--danger);font-size:12px;margin:0}
.privacy{position:absolute;bottom:24px;left:0;right:0;justify-content:center;gap:24px}
.privacy span{font-size:11.5px;font-weight:400}
.privacy svg{color:var(--accent)}
.landing .nmo__back{position:absolute;top:12px;left:10px}
.nmo__bar{gap:5px;padding:12px 16px}
.nmo__bar-peer{margin-left:6px}
.nmo__bar-peer small{font:11px monospace}
.nmo__note{overflow:auto;max-height:43%}
.find{padding:6px 12px;gap:4px;background:var(--surface);border-bottom:1px solid var(--border)}
.nmo__window{padding:18px 24px;scrollbar-width:thin}
.nmo__window .first{margin:auto;text-align:center}
.nmo__meta button{padding:3px}
.nmo__row.is-match .nmo__bubble{box-shadow:0 0 0 2px #ffb849}
.nmo__msg{max-width:min(75%,560px);min-width:0}
.nmo__row.is-out .nmo__bubble{background:linear-gradient(120deg,#137acc,#4354d5)}
.nmo__bubble{border-radius:15px;line-height:1.65;font-size:14px}
.nmo .jump{position:absolute;bottom:126px;align-self:center;box-shadow:0 5px 18px #09172b25}
.nmo__compose{padding:14px 18px}
.nmo__compose-row{align-items:center}
.nmo__draft{min-width:0;background:var(--surface-subtle);line-height:1.5;font-size:14px;padding:11px}
.nmo__compose small{font-size:11px}
.identity{position:fixed;margin:auto;border-radius:22px;width:min(360px,92vw);background:var(--surface);border:1px solid var(--border);color:var(--text);padding:0}
.identity::backdrop{background:#02091bc2;backdrop-filter:blur(5px)}
.identity section{display:grid;justify-items:center;gap:16px;text-align:center;padding:28px}
.identity .close{position:absolute;right:10px;top:10px}
.identity p{line-height:1.6}
.identity img{border-radius:12px}
.identity code{white-space:normal;overflow-wrap:anywhere;font-size:12px;user-select:all}
.toast{position:fixed;bottom:14%;left:50%;transform:translateX(-50%);padding:10px 20px;border-radius:24px;background:var(--surface);color:var(--text);border:1px solid var(--border-strong);box-shadow:0 6px 24px #0003}
@media(max-height:750px){.art{width:220px}.privacy{position:static;margin-top:20px}}
@media(max-width:860px){
 .nmo{padding:4px 0;gap:12px}
 .nmo__panes{grid-template-columns:minmax(0,1fr);height:clamp(355px,calc(100dvh - 220px),790px)}
 .tools{gap:4px}.nmo .main,.nmo .soft{padding:0 10px}
 .nmo__bar{padding:8px;gap:1px}
 .nmo__bar .nmo__avatar,.tools .soft,.brand small{display:none}
 .nmo__head h1{font-size:19px}.logo{width:35px;height:35px;border-radius:11px}
 .nmo__window,.nmo__compose{padding:10px}
 .nmo__msg{max-width:88%}
 .nmo__bar-peer small{max-width:100%}
 .landing{padding:16px}.art{width:min(70%,245px)}
 .start .main span{display:none}.privacy{position:static;margin-top:15px;gap:10px;flex-wrap:wrap}
 .landing h2{font-size:20px}.landing p{font-size:13px}
 .nmo__draft{font-size:16px}
 .nmo__note{max-height:45%}
 .nmo__bar .icon{width:28px}
}
@media(max-height:640px){.art{display:none}.privacy{display:none}.nmo__panes{min-height:320px;height:65dvh}}


.nmo{width:calc(100% - 48px)}
.nmo .nmo__thread{padding:13px 11px}
.nmo .nmo__thread-top strong{font-size:14px}
.nmo .nmo__thread-body{gap:6px}
.nmo .nmo__search input,.nmo .start input,.nmo .find input{background-color:transparent!important;border-radius:0;line-height:24px}
.nmo .nmo__bar-peer small{font-family:inherit}
.nmo .nmo__msg{overflow-wrap:anywhere}
@media(max-width:860px){
  .nmo{width:calc(100% - 20px);padding-top:10px}
  .nmo__panes{height:clamp(308px,calc(100dvh - 274px - env(safe-area-inset-bottom)),760px);border-radius:15px}
  .nmo__bar .icon{width:30px}
  .nmo .nmo__draft{min-height:44px;max-height:84px}
  .nmo__compose .hint small:first-child{display:none}
  .nmo__compose .hint{justify-content:flex-end}
  .nmo__compose{gap:4px}
  .landing{padding:12px}
}
</style>
