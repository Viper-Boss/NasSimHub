import type { SIPConfiguration, SIPLineRoute } from '../api/sip'

export function invalidSchedule(route:SIPLineRoute) {
  const s=route.schedule
  if(!s)return false
  const clock=/^(?:[01]\d|2[0-3]):[0-5]\d$/
  const allowed=new Set([...route.ring,...(route.fallback||[])])
  return !s.zone.trim() || !s.rules.length || !route.ring.length || s.rules.some(r=>
    !r.name.trim() || !clock.test(r.start) || !clock.test(r.end) ||
    (r.day==='holiday'&&!s.holidays?.length) ||
    (r.mode==='subset'&&(!r.members?.length||r.members.some(n=>!allowed.has(n)))))
}

export function bindGroup(c: SIPConfiguration, r: SIPLineRoute, id: string) {
  const group = c.groups?.find((g) => g.id === id)
  r.group_id = group?.id
  if (!group) return
  r.ring = [...group.members]
  r.fallback = r.fallback?.filter((n) => !r.ring.includes(n)) || []
  if (!r.ring.length) {
    r.schedule = undefined
    r.fallback = []
    r.no_answer = undefined
    r.allow_transfer = false
  }
}
export function syncGroup(c: SIPConfiguration, group: string) {
  c.lines.filter((r) => r.group_id === group).forEach((r) => bindGroup(c, r, group))
}
export function routeStages(r: SIPLineRoute) {
  if (!r.ring.length) return []
  const groups = r.sequential ? r.ring.map((n) => [n]) : [r.ring]
  if (r.fallback?.length) groups.push(r.fallback)
  const each = r.ring_seconds || Math.max(4, Math.floor(30 / groups.length))
  return groups.map((members, i) => ({ members, start: i * each, end: (i + 1) * each }))
}
