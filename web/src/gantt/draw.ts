import type { BaselineRow, Dependency, ScheduledItem } from '../api'
import { t } from '../i18n'
import { dayOf, parts, type Day } from './time'

// Geometry and wording shared by the Gantt view and its printout.

export const ROW = 28

export type Zoom = 'day' | 'week' | 'month' | 'quarter'
const MONTHS = [t('Oca'), t('Şub'), t('Mar'), t('Nis'), t('May'), t('Haz'), t('Tem'), t('Ağu'), t('Eyl'), t('Eki'), t('Kas'), t('Ara')]

export type Row = { it: ScheduledItem; start: Day; finish: Day; depth: number; hasKids: boolean }

export function isCrit(d: Dependency, rows: Row[], rowOf: Map<string, number>): boolean {
  return rows[rowOf.get(d.predecessor_id)!].it.critical && rows[rowOf.get(d.successor_id)!].it.critical
}

// depPath draws an elbow arrow between the anchor points the link type names:
// FS end→start, SS start→start, FF end→end, SF start→end.
export function depPath(d: Dependency, rows: Row[], rowOf: Map<string, number>, x: (d: Day) => number, h = ROW): string {
  const pi = rowOf.get(d.predecessor_id)!
  const si = rowOf.get(d.successor_id)!
  const p = rows[pi]
  const s = rows[si]
  const edge = (r: Row, end: boolean) => (r.it.type === 'milestone' ? x(r.finish + 1) : end ? x(r.finish + 1) : x(r.start))
  const fromEnd = d.type === 'FS' || d.type === 'FF'
  const toStart = d.type === 'FS' || d.type === 'SS'
  const x1 = edge(p, fromEnd)
  const x2 = edge(s, !toStart)
  const y1 = pi * h + h / 2
  const y2 = si * h + h / 2
  const a = x1 + (fromEnd ? 8 : -8)
  const b = x2 + (toStart ? -8 : 8)
  const ym = y1 + (y2 > y1 ? h / 2 : -h / 2)
  if (fromEnd === toStart) {
    // FS / SF: straight elbow when there is room, else a detour between rows.
    const room = toStart ? b >= a : b <= a
    return room ? `M${x1} ${y1} H${b} V${y2} H${x2}` : `M${x1} ${y1} H${a} V${ym} H${b} V${y2} H${x2}`
  }
  const v = toStart ? Math.min(a, b) : Math.max(a, b) // SS / FF
  return `M${x1} ${y1} H${v} V${y2} H${x2}`
}

export type HeadCell = { key: string; x: number; w: number; label: string; top: boolean }

// timeHeader builds the two header rows for the visible days only.
export function timeHeader(zoom: Zoom, origin: Day, days: number, ppd: number, lo: Day, hi: Day): HeadCell[] {
  const out: HeadCell[] = []
  const end = origin + days
  const push = (top: boolean, from: Day, to: Day, label: string) => {
    if (to < lo || from > hi) return
    out.push({ key: (top ? 't' : 'b') + from, x: (from - origin) * ppd, w: (Math.min(to, end) - from) * ppd, label, top })
  }
  const monthStart = (d: Day) => {
    const p = parts(d)
    return dayOf(p.y, p.m, 1)
  }
  const nextMonth = (d: Day) => {
    const p = parts(d)
    return dayOf(p.y, p.m + 1, 1)
  }
  // Top row: months (day, week) or years (month, quarter).
  for (let d = zoom === 'day' || zoom === 'week' ? monthStart(origin) : dayOf(parts(origin).y, 0, 1); d < end; ) {
    const p = parts(d)
    const n = zoom === 'day' || zoom === 'week' ? nextMonth(d) : dayOf(p.y + 1, 0, 1)
    push(true, Math.max(d, origin), n, zoom === 'day' || zoom === 'week' ? `${MONTHS[p.m]} ${p.y}` : String(p.y))
    d = n
  }
  // Bottom row: days, weeks (Mondays), months or quarters.
  for (let d = origin; d < end; ) {
    const p = parts(d)
    let n: Day
    let label: string
    switch (zoom) {
      case 'day':
        n = d + 1
        label = String(p.day)
        break
      case 'week':
        n = d + 7
        label = String(p.day)
        break
      case 'month':
        n = nextMonth(d)
        label = MONTHS[p.m]
        break
      default:
        n = dayOf(p.y, p.m - (p.m % 3) + 3, 1)
        label = t('Ç{v}', { v: Math.floor(p.m / 3) + 1 })
    }
    push(false, d, n, label)
    d = n
  }
  return out
}

export function variance(d: number | null | undefined): string {
  if (d == null) return ''
  return d === 0 ? '0g' : `${d > 0 ? '+' : ''}${d}g`
}

export function rowVariance(b?: BaselineRow): string {
  if (!b) return ''
  if (b.state === 'added') return t('yeni')
  return variance(b.finish_variance_days)
}

export function varClass(b?: BaselineRow): string {
  const d = b?.finish_variance_days
  return d && d > 0 ? 'var late' : d && d < 0 ? 'var early' : 'var'
}

export function baseTip(b?: BaselineRow): string {
  if (!b) return ''
  if (b.state === 'added') return t('\nBaseline: yok (sonradan eklendi)')
  return t('\nBaseline: {baseline_start} → {baseline_finish} · başlangıç {start_variance_days}, bitiş {finish_variance_days}, süre {duration_variance_days}', { baseline_start: b.baseline_start, baseline_finish: b.baseline_finish, start_variance_days: variance(b.start_variance_days), finish_variance_days: variance(b.finish_variance_days), duration_variance_days: variance(b.duration_variance_days) })
}
