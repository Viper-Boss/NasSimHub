import { validRsrp, type Point } from './moduleContacts'

export type Metric = 'cpu' | 'memory' | 'temperature' | 'signal' | 'rsrp' | 'free'

function reading(point: Point, key: Metric) {
  const v = point[key]
  if (v == null || !Number.isFinite(v)) return null
  if (key === 'rsrp') return validRsrp(v)
  if (key === 'free') return v < 0 ? null : v / 1048576
  if (key === 'temperature') return v >= -80 && v <= 150 ? v : null
  return v >= 0 && v <= 100 ? v : null
}

export function vitalSeries(points: Point[], key: Metric) {
  const values = points.map(point => reading(point, key))
  const valid = values.filter((v): v is number => v != null)
  if (!valid.length) return null
  const min = Math.min(...valid)
  const max = Math.max(...valid)
  const fixed = key !== 'temperature' && key !== 'free'
  const floor = key === 'rsrp' ? -160 : fixed ? 0 : min - Math.max((max-min) * .08, .5)
  const span = key === 'rsrp' ? 120 : fixed ? 100 : max + min - 2 * floor
  const start = Date.parse(points[0]!.at)
  const end = Date.parse(points[points.length-1]!.at)
  let path = ''
  let previous: Point | undefined
  let previousTime = 0
  const dots: { x: number; y: number; at: string; value: number }[] = []
  for (const [i, point] of points.entries()) {
    const at = Date.parse(point.at)
    const value = values[i]
    if (value == null) { previous = undefined; continue }
    const x = end > start ? 3 + (at - start) / (end - start) * 274 : 140
    const y = 53 - (value - floor) / span * 49
    const gap = !previous || at <= previousTime || at - previousTime > 45000 ||
      (point.uptime > 0 && previous.uptime > point.uptime)
    path += (gap ? 'M' : 'L') + x.toFixed(2) + ',' + y.toFixed(2) + ' '
    dots.push({x, y, at:point.at, value})
    previous = point
    previousTime = at
  }
  return { min, max, start, end, dots, path, last: values.at(-1) }
}
