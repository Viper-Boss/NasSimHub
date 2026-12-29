import { expect, it } from 'vitest'
import { defaults, rotationPreview } from '../src/api/hubOps'

it('keeps scheduling and incremental copies opt-in, previews the same rotation for full and incremental copies', () => {
  expect(defaults()).toMatchObject({ backup: false, backupAt: '', drillDays: 0, incremental: false })
  const list = ['3.inc', '2.tgz', '1.inc'].map(name => ({ name, at: 1, size: 1 }))
  expect(rotationPreview(list, 2)).toEqual(list.slice(1))
  expect(rotationPreview(list, 1)).toEqual(list)
  expect(rotationPreview(list, 4)).toEqual([])
  for (const invalid of [0, -1, 1.2, 11]) expect(rotationPreview(list, invalid)).toEqual([])
  expect(list.length).toBe(3)
})
