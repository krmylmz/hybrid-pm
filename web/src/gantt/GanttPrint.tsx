import { useState } from 'react'
import type { BaselineRow, Dependency } from '../api'
import { dmy, num, t } from '../i18n'
import { pageSize, type PrintOptions } from '../print'
import PrintDialog, { PrintHeader, type PrintHead } from '../PrintDialog'
import { depPath, isCrit, rowVariance, timeHeader, varClass, type Row, type Zoom } from './draw'
import { formatDay, parseDay, parts, today, type Day, type WorkCalendar } from './time'

// Gantt printout (ADR 0050). The screen view is virtualised, so the plan is
// drawn again page by page: every page has the letterhead, the task columns,
// its own time axis and the legend. "Fit" squeezes the whole date range into
// one page width; a fixed scale spreads it over pages side by side.

const RH = 21 // row height
const AXIS = 34
const HEAD = 72 // letterhead
const FOOT = 26
const MAX_PAGES = 200
const FIXED: Record<Zoom, number> = { day: 20, week: 7, month: 2.4, quarter: 1 }

type Scale = 'fit' | Zoom
type Props = {
  title: string
  rows: Row[]
  rowOf: Map<string, number>
  deps: Dependency[]
  calendar: WorkCalendar
  start: string
  finish: string
  baseline: string | null
  baseOf: Map<string, BaselineRow>
}

// zoomFor picks the axis whose labels still fit at ppd pixels per day.
const zoomFor = (ppd: number): Zoom => (ppd >= 13 ? 'day' : ppd >= 2.6 ? 'week' : ppd >= 0.85 ? 'month' : 'quarter')

export default function GanttPrint({ onClose, ...p }: Props & { onClose: () => void }) {
  const [scale, setScale] = useState<Scale>('fit')
  const [links, setLinks] = useState(true)
  const [range, setRange] = useState(() => ({
    from: formatDay(Math.min(parseDay(p.start), ...p.rows.map((r) => r.start))),
    to: formatDay(Math.max(parseDay(p.finish), ...p.rows.map((r) => r.finish))),
  }))
  return (
    <PrintDialog
      title={t('{title}: proje planı', { title: p.title })}
      onClose={onClose}
      extra={
        <>
          <label>
            {t('Ölçek')}
            <select value={scale} onChange={(e) => setScale(e.target.value as Scale)}>
              <option value="fit">{t('Sayfa genişliğine sığdır')}</option>
              <option value="day">{t('Gün')}</option>
              <option value="week">{t('Hafta')}</option>
              <option value="month">{t('Ay')}</option>
              <option value="quarter">{t('Çeyrek')}</option>
            </select>
          </label>
          <label>
            {t('Başlangıç')}
            <input type="date" value={range.from} max={range.to} onChange={(e) => e.target.value && setRange({ ...range, from: e.target.value })} />
          </label>
          <label>
            {t('Bitiş')}
            <input type="date" value={range.to} min={range.from} onChange={(e) => e.target.value && setRange({ ...range, to: e.target.value })} />
          </label>
          <label className="check">
            <input type="checkbox" checked={links} onChange={(e) => setLinks(e.target.checked)} /> {t('Bağlantılar')}
          </label>
        </>
      }
    >
      {(o, head) => <Pages {...p} o={o} head={head} scale={scale} links={links} from={parseDay(range.from)} to={Math.max(parseDay(range.from), parseDay(range.to))} />}
    </PrintDialog>
  )
}

function Pages({ o, head, scale, links, from, to, ...p }: Props & { o: PrintOptions; head: PrintHead; scale: Scale; links: boolean; from: Day; to: Day }) {
  const { width, height } = pageSize(o)
  const cols = { wbs: 44, dur: 34, start: 62, finish: 62, var: p.baseline ? 38 : 0 }
  const grid = Math.round(Math.min(width * 0.5, 230 + cols.wbs + cols.dur + cols.start + cols.finish + cols.var))
  const chart = width - grid

  // Two spare days on the right keep milestones and arrows inside.
  const zoom = scale === 'fit' ? zoomFor(Math.min(FIXED.day, chart / (to - from + 3))) : scale
  const origin = zoom === 'week' ? from - (parts(from).iso - 1) : from
  const span = to - origin + 3
  const px = scale === 'fit' ? Math.min(FIXED.day, chart / span) : FIXED[scale]
  // Days on one page; whole weeks, so week labels stay Mondays.
  const room = Math.max(1, Math.floor(chart / px))
  const perPage = scale === 'fit' ? span : zoom === 'week' ? Math.max(7, room - (room % 7)) : room

  // Rows that touch the chosen dates; summaries stay for context.
  const rows = p.rows.map((r, i) => ({ r, i })).filter(({ r }) => r.start <= to && r.finish >= from)
  const at = new Map(rows.map(({ r }, i) => [r.it.id, i]))
  const list = rows.map(({ r }) => r)
  const fit = Math.max(1, Math.floor((height - HEAD - AXIS - FOOT) / RH))
  const down = Math.max(1, Math.ceil(list.length / fit))
  const across = Math.max(1, Math.ceil(span / perPage))
  const total = down * across

  if (list.length === 0) return <p className="print-page print-msg">{t('Bu tarih aralığında iş yok.')}</p>
  if (total > MAX_PAGES)
    return <p className="print-page print-msg">{t('Bu ayarlarla {n} sayfa çıkıyor (en fazla {max}). Daha kaba bir ölçek, daha kısa bir tarih aralığı ya da A3 seçin.', { n: num(total), max: MAX_PAGES })}</p>

  const linked = links ? p.deps.filter((d) => at.has(d.predecessor_id) && at.has(d.successor_id)) : []
  const td = today()
  const pages = []
  for (let v = 0; v < down; v++)
    for (let h = 0; h < across; h++) {
      const lo = origin + h * perPage
      const n = Math.min(perPage, span - h * perPage)
      const first = v * fit
      const part = list.slice(first, first + fit)
      const x = (d: Day) => (d - lo) * px
      const w = Math.min(chart, n * px)
      const bodyH = part.length * RH
      const shade = (zoom === 'day' || zoom === 'week') && px >= 2.6
      const mine = linked.filter((d) => {
        const a = at.get(d.predecessor_id)!
        const b = at.get(d.successor_id)!
        return Math.max(a, b) >= first && Math.min(a, b) < first + fit
      })
      pages.push(
        <article key={`${v}-${h}`} className="print-page gp" style={{ height }}>
          <PrintHeader
            o={o}
            head={head}
            subtitle={t('{from} – {to} · bitiş {finish}', { from: dmy(formatDay(from)), to: dmy(formatDay(to)), finish: dmy(p.finish) }) + (p.baseline ? t(' · baseline: {name}', { name: p.baseline }) : '')}
          />
          <div className="gp-table">
            <div className="gp-grid" style={{ width: grid }}>
              <div className="gp-row gp-cols" style={{ height: AXIS }}>
                <span style={{ width: cols.wbs }}>{t('WBS')}</span>
                <span className="gp-name">{t('Ad')}</span>
                <span className="n" style={{ width: cols.dur }}>{t('Gün')}</span>
                <span style={{ width: cols.start }}>{t('Başlangıç')}</span>
                <span style={{ width: cols.finish }}>{t('Bitiş')}</span>
                {cols.var > 0 && <span className="n" style={{ width: cols.var }}>{t('Sapma')}</span>}
              </div>
              {part.map((r) => (
                <div key={r.it.id} className={'gp-row' + (r.it.critical ? ' crit' : '') + (r.hasKids ? ' sum' : '')} style={{ height: RH }}>
                  <span style={{ width: cols.wbs }}>{r.it.wbs}</span>
                  <span className="gp-name" style={{ paddingLeft: r.depth * 9 }}>
                    {r.it.title}
                  </span>
                  <span className="n" style={{ width: cols.dur }}>{r.it.duration_days}</span>
                  <span style={{ width: cols.start }}>{dmy(r.it.start_date)}</span>
                  <span style={{ width: cols.finish }}>{dmy(r.it.finish_date)}</span>
                  {cols.var > 0 && (
                    <span className={'n ' + varClass(p.baseOf.get(r.it.id))} style={{ width: cols.var }}>
                      {rowVariance(p.baseOf.get(r.it.id))}
                    </span>
                  )}
                </div>
              ))}
            </div>
            <div className="gp-chart" style={{ width: chart }}>
              <div className="gp-axis" style={{ height: AXIS }}>
                {timeHeader(zoom, lo, n, px, lo, lo + n).map((c) => (
                  <div key={c.key} className={c.top ? 'top' : undefined} style={{ left: c.x, width: Math.min(c.w, w - c.x) }}>
                    {/* A sliver of a month at the page edge has no room for its name. */}
                    {c.w >= (c.top ? 48 : zoom === 'month' ? 18 : 0) ? c.label : ''}
                  </div>
                ))}
              </div>
              <svg width={chart} height={bodyH} viewBox={`0 ${first * RH} ${chart} ${bodyH}`}>
                <defs>
                  <marker id={`gp-arrow-${v}-${h}`} viewBox="0 0 6 6" refX="5" refY="3" markerWidth="5" markerHeight="5" orient="auto">
                    <path d="M0,0 L6,3 L0,6 z" fill="context-stroke" />
                  </marker>
                </defs>
                {shade && Array.from({ length: Math.ceil(n) }, (_, i) => lo + i).map((d) => (p.calendar.isWorking(d) ? null : <rect key={d} x={x(d)} y={first * RH} width={px} height={bodyH} className="g-off" />))}
                {part.map((r, i) => (
                  <line key={r.it.id} x1={0} x2={chart} y1={(first + i + 1) * RH} y2={(first + i + 1) * RH} className="gp-line" />
                ))}
                {td >= lo && td < lo + n && <line x1={x(td)} x2={x(td)} y1={first * RH} y2={first * RH + bodyH} className="g-today" />}
                {mine.map((d) => (
                  <path key={d.id} d={depPath(d, list, at, x, RH)} className={'g-dep' + (isCrit(d, list, at) ? ' crit' : '')} markerEnd={`url(#gp-arrow-${v}-${h})`} />
                ))}
                {part.map((r, i) => (
                  <Bar key={r.it.id} r={r} y={(first + i) * RH} x={x} px={px} base={p.baseOf.get(r.it.id)} />
                ))}
              </svg>
            </div>
          </div>
          <footer className="gp-foot">
            <span>
              <i className="lg crit" /> {t('kritik yol')} <i className="lg norm" /> {t('görev')} <i className="lg gp-sum" /> {t('özet')} <i className="lg ms" /> {t('milestone')}
              {p.baseline && (
                <>
                  {' '}
                  <i className="lg base" /> {t('baseline')}
                </>
              )}{' '}
              <i className="lg gp-today" /> {t('bugün')}
            </span>
            <span>{t('Sayfa {n} / {total}', { n: v * across + h + 1, total })}</span>
          </footer>
        </article>,
      )
    }
  return <>{pages}</>
}

function Bar({ r, y, x, px, base }: { r: Row; y: number; x: (d: Day) => number; px: number; base?: BaselineRow }) {
  const x0 = x(r.start)
  const w = Math.max(2, (r.finish - r.start + 1) * px)
  const crit = r.it.critical ? ' crit' : ''
  const ms = r.it.type === 'milestone'
  const end = x(r.finish + 1)
  return (
    <>
      {base?.baseline_start && base.baseline_finish && (ms ? <path d={`M${x(parseDay(base.baseline_finish) + 1)} ${y + 12} l4 4 l-4 4 l-4 -4 z`} className="g-base" /> : <rect x={x(parseDay(base.baseline_start))} y={y + 16} width={Math.max(2, (parseDay(base.baseline_finish) - parseDay(base.baseline_start) + 1) * px)} height={3} className="g-base" />)}
      {ms ? (
        <path d={`M${end} ${y + 4} l6 6 l-6 6 l-6 -6 z`} className={'g-ms' + crit} />
      ) : r.hasKids ? (
        <path d={`M${x0} ${y + 6} h${w} v7 l-4 -3 H${x0 + Math.min(4, w)} l${-Math.min(4, w)} 3 z`} className={'g-sum' + crit} />
      ) : (
        <rect x={x0} y={y + 5} width={w} height={10} rx={2} className={'g-bar' + crit + (r.it.duration_estimated ? ' est' : '')} />
      )}
      {r.it.deadline && <path d={`M${x(parseDay(r.it.deadline) + 1)} ${y + 5} l-3 -4 h6 z`} className="g-deadline" />}
    </>
  )
}
