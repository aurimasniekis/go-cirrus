/**
 * zonedTime is the instant of a wall-clock hour on a local date in a time
 * zone (ms). Around a daylight-saving change the hour that does not exist
 * resolves to the next one.
 */
export function zonedTime(date: string, hour: number, timeZone: string): number {
  const [y, m, d] = date.split('-').map(Number)
  const guess = Date.UTC(y!, m! - 1, d!, hour)
  // The zone's offset at the guess, applied twice so a change between the guess and the answer settles.
  let t = guess - offsetOf(guess, timeZone)
  t = guess - offsetOf(t, timeZone)
  return t
}

/** offsetOf is how far a zone's wall clock is ahead of UTC at an instant (ms). */
function offsetOf(t: number, timeZone: string): number {
  const parts = new Intl.DateTimeFormat('en-US', { timeZone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric' }).formatToParts(t)
  const get = (type: string) => Number(parts.find((p) => p.type === type)?.value ?? 0)
  const wall = Date.UTC(get('year'), get('month') - 1, get('day'), get('hour'), get('minute'), get('second'))
  return wall - Math.floor(t / 1000) * 1000
}
