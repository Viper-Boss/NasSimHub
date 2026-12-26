type Health = { in_call: boolean; diagnostics?: { alerts: string[] } }
const blocking = new Set(['hot', 'space', 'data', 'storage_error', 'offline', 'boot_fault', 'disk_risk', 'recovery_paused', 'stale_link'])

export function upgradeHealthy(device: Health): boolean {
  const alerts = device.diagnostics?.alerts
  return !device.in_call && Array.isArray(alerts) && !alerts.some(key => blocking.has(key))
}

// One tracker per accepted operation. Only distinct post-submit samples
// count. A normal reboot can cross an offline interval or report "restart".
export function watchStickUpgrade(installed: number, expected: number, lastSeen: string) {
  let previous = Date.parse(lastSeen)
  let observedNew = false
  let samples = 0
  return (device?: Health & { last_seen: string; version: number; registered: boolean }) => {
    if (!device) {
      samples = 0
      return 'waiting'
    }
    const now = Date.parse(device.last_seen)
    if (!Number.isFinite(now) || !Number.isFinite(previous)) return 'unhealthy'
    if (now <= previous) return 'waiting'
    previous = now
    if (device.version !== expected) {
      if (observedNew || (device.version && device.version !== installed)) return 'rollback'
      return 'waiting'
    }
    observedNew = true
    if (!upgradeHealthy(device)) return 'unhealthy'
    if (!device.registered) {
      samples = 0
      return 'waiting'
    }
    return ++samples >= 2 ? 'ready' : 'first'
  }
}
