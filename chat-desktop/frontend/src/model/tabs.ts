export function fittingTabs(widths: number[], room: number, chosen: number): number[] {
  const all = widths.map((_, i) => i)
  if (widths.reduce((sum, width) => sum + width, 0) <= room) return all
  const kept = new Set<number>()
  let left = room
  const take = (i: number) => {
    kept.add(i)
    left -= widths[i]
  }
  if (chosen >= 0) take(chosen)
  for (const i of all) {
    if (kept.has(i)) continue
    if (widths[i] > left) break
    take(i)
  }
  return all.filter((i) => kept.has(i))
}
