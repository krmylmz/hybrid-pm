// Civil dates as whole days since 1970-01-01 (UTC), like internal/schedule.Day.
// Schedules are in working days, never instants, so no time zones here.

export type Day = number

const MS_PER_DAY = 86_400_000

export function parseDay(s: string): Day {
  const [y, m, d] = s.split('-').map(Number)
  return Math.round(Date.UTC(y, m - 1, d) / MS_PER_DAY)
}

export function formatDay(d: Day): string {
  return new Date(d * MS_PER_DAY).toISOString().slice(0, 10)
}

export function today(): Day {
  const n = new Date()
  return Math.round(Date.UTC(n.getFullYear(), n.getMonth(), n.getDate()) / MS_PER_DAY)
}

export function parts(d: Day): { y: number; m: number; day: number; iso: number } {
  const t = new Date(d * MS_PER_DAY)
  return { y: t.getUTCFullYear(), m: t.getUTCMonth(), day: t.getUTCDate(), iso: t.getUTCDay() || 7 }
}

export function dayOf(y: number, m: number, day: number): Day {
  return Math.round(Date.UTC(y, m, day) / MS_PER_DAY)
}

// The project's working calendar as the schedule API reports it.
export type CalendarInfo = { non_working_weekdays: number[]; exceptions: Record<string, boolean> }

export class WorkCalendar {
  private off: Set<number>
  private ex: Map<Day, boolean>
  constructor(info?: CalendarInfo | null) {
    this.off = new Set(info?.non_working_weekdays ?? [6, 7])
    this.ex = new Map(Object.entries(info?.exceptions ?? {}).map(([k, v]) => [parseDay(k), v]))
  }
  isWorking(d: Day): boolean {
    const e = this.ex.get(d)
    if (e !== undefined) return e
    return !this.off.has(parts(d).iso)
  }
  // nextWorking returns d, or the first working day after it.
  nextWorking(d: Day): Day {
    for (let i = 0; i < 3660 && !this.isWorking(d); i++) d++
    return d
  }
  // workingDays counts working days in [a, b].
  workingDays(a: Day, b: Day): number {
    let n = 0
    for (let d = a; d <= b; d++) if (this.isWorking(d)) n++
    return n
  }
}
