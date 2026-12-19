import assert from 'node:assert/strict'
import test from 'node:test'
import { moduleRows, readModuleRoutes } from '../src/state/moduleContacts.ts'

const lines = ['a', 'b', 'c', 'd'].map((id, index) => ({
  device_imei: id, model: 'same', iccid: 'rsh:' + id + ':2', phone_number: ' 555010' + index + ' '
}))
const routes = readModuleRoutes({ devices: [
  { id: 'b', line_epoch: 2, paths: { usb: { address: '192.0.2.20' } } },
  { id: 'a', line_epoch: 2, paths: { wifi: { address: '192.0.2.10' }, usb: { address: '192.0.2.1' } } },
  { id: 'c', line_epoch: 2, paths: { bluetooth: 'paired' } }
] })

test('four identical models retain their own number and address regardless of list order', () => {
  const rows = moduleRows(lines, [], routes, true)
  assert.deepEqual(rows.map(row => [row.number, row.ip, row.usb]), [
    ['5550100', '192.0.2.10', false], ['5550101', '192.0.2.20', true],
    ['5550102', '', false], ['5550103', '', false]
  ])
})

test('no transport addresses for non-admins and no stale details after SIM replacement', () => {
  assert.ok(moduleRows(lines, [], routes, false).every(row => !row.ip))
  const swapped = moduleRows([{ ...lines[0], iccid: 'rsh:a:1' }], [], routes, true)[0]
  assert.equal(swapped.ip, '')
  assert.equal(swapped.number, '')
  assert.equal(moduleRows(lines, [], readModuleRoutes(null), true)[0].number, '5550100')
})

test('only use a fallback number from the same device and current SIM', () => {
  const local = { device_imei: 'a', iccid: 'sim', phone_number: '' }
  const device = { imei: 'a', sim_inserted: true, current_iccid: 'sim',
    sim: { iccid: 'sim', phone_number: '5550123' }, private_ip: '192.0.2.50' }
  const [row] = moduleRows([local], [device], routes, true)
  assert.equal(row.number, '5550123')
  assert.equal(row.ip, '192.0.2.50')
  assert.equal(moduleRows([local], [device], routes, false)[0].ip, '')
  assert.equal(moduleRows([local], [{ ...device, current_iccid: 'other' }], routes, true)[0].number, '')
})
