import test from 'node:test'
import assert from 'node:assert/strict'
import { readModuleRoutes } from '../src/state/moduleContacts.ts'
import { imsText } from '../src/i18n/fleetVitals.ts'
test('IMS distinguishes absent interface, unregistered, no data and offline',()=>{
 const row={id:'demo',line_epoch:4,online:true,registered:true,diagnostics:{voice:'no_imsa',voice_roaming:true}}
 const read=()=>readModuleRoutes({devices:[row]}).get('demo').vitals
 assert.equal(imsText(read().ims,'zh-CN'),'设备未提供 IMS 接口')
 assert.equal(read().roaming,true)
 row.diagnostics.voice='unregistered'
 assert.equal(imsText(read().ims,'en-US'),'Not registered')
 row.diagnostics.voice='future'
 assert.equal(read().ims,'unknown')
 row.online=false
 row.diagnostics.voice='volte'
 assert.equal(read().ims,'unknown')
})
