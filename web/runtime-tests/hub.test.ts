import {expect,it,afterEach} from 'vitest'
import {nextTick} from 'vue'
import {allowAlert,localQuiet,loadHubLayout,hubLayout,setPrivacy} from '../src/state/hubLayout'
import {moveTile,tileStyle,resetLayout} from '../src/state/hubTileActions'
import {safeReport,phoneList,type HubStatus} from '../src/api/hubOps'

afterEach(()=>{setPrivacy(false);localQuiet.enabled=false;localQuiet.vip='';localStorage.clear();sessionStorage.clear()})
it('keeps private settings and dashboard order scoped to an account',async()=>{
  loadHubLayout('first')
  moveTile(0,1)
  hubLayout.tiles[0]!.expanded=true
  await nextTick()
  expect(tileStyle('stats').order).toBe(1)
  expect(tileStyle('stats').gridTemplateColumns).toContain('repeat')
  loadHubLayout('second')
  expect(tileStyle('stats').order).toBe(2)
  await nextTick()
  loadHubLayout('first')
  expect(tileStyle('stats').order).toBe(1)
  resetLayout()
  expect(tileStyle('stats').order).toBe(2)
})
it('mutes incoming alerts across midnight with priority and privacy exceptions',()=>{
  Object.assign(localQuiet,{enabled:true,from:22,to:7,vip:'13800000000'})
  expect(allowAlert('+8613800000000',2)).toBe(true)
  expect(allowAlert('10086',0)).toBe(false)
  expect(allowAlert('10086',7)).toBe(true)
  expect(allowAlert('10086',22)).toBe(false)
  setPrivacy(true)
  expect(allowAlert('13800000000',12)).toBe(false)
  expect(document.documentElement.classList.contains('hub-private')).toBe(true)
})
it('excludes message content, channel IDs, asset keys and recordings from exported diagnostics',()=>{
 const status={ready:true,backups:[],inbox:[{transcript:'confidential'}],journal:{warnings:{secret:true},events:[{text:'confidential',at:123,level:'ok'}],samples:[{at:100,signals:{private:76}}]}} as unknown as HubStatus
 const data=safeReport(status)
 expect(data).not.toMatch(/confidential|secret|private/)
 expect(data).toContain('76')
 expect(phoneList(' 10086，10010\n 95533 ')).toEqual(['10086','10010','95533'])
})
