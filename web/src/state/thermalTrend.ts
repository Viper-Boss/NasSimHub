import type { Vitals } from './moduleContacts'

// A correlated load and heat signal, never presented as a power measurement.
export function thermalTrend(node: Vitals) {
  if (!node.active) return null
  const t = node.temperature
  const level = t == null ? 'unknown' : t >= 90 ? 'critical' : t >= 75 ? 'hot' : 'normal'
  const last = node.history.at(-1)
  const seen = Date.parse(node.seen ?? '')
  const end = Date.parse(last?.at ?? '')
  let seconds = 0
  let change: number | null = null
  if (last && Number.isFinite(seen) && seen >= end && seen - end < 45000 &&
      t != null && t >= 75 && node.online != null) {
    let newer = last
    for (let i=node.history.length-1;i>=0;i--) {
      const point=node.history[i]!
      const stamp=Date.parse(point.at)
      const gap=Date.parse(newer.at)-stamp
      if (!Number.isFinite(gap) || (i!==node.history.length-1 && gap<=0) || gap>45000 ||
          (seen-stamp)/1000 > node.online+1 || point.uptime<=0 || point.uptime>newer.uptime ||
          point.cpu==null || !(point.cpu>=70 && point.cpu<=100) ||
          point.temperature==null || !(point.temperature>=75 && point.temperature<=150)) break
      seconds=Math.floor((end-stamp)/1000)
      change=Number((t-point.temperature).toFixed(1))
      newer=point
    }
  }
  return { level, sustained:seconds>=240, minutes:Math.floor(seconds/60), change }
}
