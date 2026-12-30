import { expect, it } from 'vitest'
import { createMemberPayload, createMemberUpdatePayload, parseMemberGrants } from '../src/api/contract'
import { authorizationScopeChanged } from '../src/state/session'

it('retains explicit denial on the wire and resets the cached account scope after permission changes', () => {
  const input = { username: 'member', password: 'example testing only', ios_pairing_enabled: false, line_ids: ['a', 'b'], line_permissions: { a: 0, b: 2 } }
  expect(createMemberPayload(input).line_permissions).toEqual(input.line_permissions)
  expect(createMemberUpdatePayload({ ...input, enabled: true, revision: 1 }).line_permissions).toEqual(input.line_permissions)
  const before = { userID: 'test', role: 'member', allowedLineIDs: ['a', 'b'] }
  expect(authorizationScopeChanged(before, { ...before, linePermissions: { a: 15 } })).toBe(false)
  expect(authorizationScopeChanged(before, { ...before, linePermissions: input.line_permissions })).toBe(true)
  for (const mask of [16, -1, 0.5, '1', null]) expect(() => parseMemberGrants({ a: mask })).toThrow()
})
