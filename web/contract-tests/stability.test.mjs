import test from 'node:test'
import assert from 'node:assert/strict'
import { readModuleRoutes } from '../src/state/moduleContacts.ts'
import { statusLabel, wear } from '../src/state/nodeStability.ts'
import { upgradeHealthy } from '../src/state/stickUpgradeHealth.ts'

test('offline devices retain outage evidence but not live health or credentials',()=>{
  const devices=[{id:'a',line_epoch:4,online:false,paths:{wifi:{certificate:'private'}},
    diagnostics:{availability:{state:'offline',failures:6,reason:'timeout'},system_health:{boot:'ok'}}}]
  const data=readModuleRoutes({devices},true).get('a')
  assert.equal(data.vitals.stability.availability.failures,6)
  assert.equal(data.vitals.stability.system_health,undefined)
  assert.ok(!JSON.stringify(data).includes('private'))
  assert.equal(readModuleRoutes({devices}).get('a').vitals.stability,undefined)
  devices[0].online=true
  assert.equal(readModuleRoutes({devices},true).get('a').vitals.stability.system_health.boot,'ok')
})
test('unknown wear and failure codes are never presented as healthy',()=>{
  assert.equal(wear(0,true),'未知')
  assert.equal(wear(1,false),'0–10%')
  assert.equal(wear(11,true),'超过估计寿命')
  assert.equal(statusLabel('__proto__',true),'未知')
  assert.match(statusLabel('timeout',true),/不能确定/)
  for(const key of ['disk_risk','boot_fault','recovery_paused','stale_link']) assert.equal(upgradeHealthy({diagnostics:{alerts:[key]}}),false)
  assert.equal(upgradeHealthy({diagnostics:{alerts:['slow_stop']}}),true)
})
