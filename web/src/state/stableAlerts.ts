// Require two consecutive successful observations of each count. Offline
// pulls, slow responses and incomplete API replies do not mean "recovered".
export function stableAlerts() {
  let sample: Record<string, number> | undefined,
    at = 0
  const active: Record<string, number> = {}
  return (next: Record<string, number>, now: number) => {
    const raised: string[] = [],
      cleared: string[] = []
    if (sample && now > at && now - at < 55000) {
      for (const name of new Set([...Object.keys(active), ...Object.keys(next)])) {
        const count = next[name] ?? 0,
          previous = active[name] ?? 0
        if ((sample[name] ?? 0) !== count || previous === count) continue
        if (count > previous) raised.push(name)
        else cleared.push(name)
        if (count) active[name] = count
        else delete active[name]
      }
    }
    at = now
    sample = { ...next }
    return { active: { ...active }, raised, cleared }
  }
}
