import { useEffect, useRef, useState, type ReactNode } from 'react'

// Small SVG charts for the report tabs (ADR 0038), no npm deps (like the
// Gantt, ADR 0010). Colours are the validated reference palette slots
// (--series-1..5 on .viz, light and dark steps in index.css), assigned in
// fixed order per series, never by rank. Every chart has a hover readout
// and the report next to it keeps a table view of the same numbers.

export type Series = { key: string; label: string; color: string }

export function Legend({ series }: { series: Series[] }) {
  if (series.length < 2) return null
  return (
    <div className="viz-legend">
      {series.map((s) => (
        <span key={s.key}>
          <i style={{ background: s.color }} />
          {s.label}
        </span>
      ))}
    </div>
  )
}

export type Tile = { k: string; v: ReactNode; s?: ReactNode; tone?: 'green' | 'amber' | 'red' }

export function Tiles({ items }: { items: Tile[] }) {
  return (
    <div className="viz-tiles">
      {items.map((x) => (
        <div key={x.k} className={x.tone ? `viz-tile tone-${x.tone}` : 'viz-tile'}>
          <div className="k">{x.k}</div>
          <div className="v">{x.v}</div>
          {x.s && <div className="s">{x.s}</div>}
        </div>
      ))}
    </div>
  )
}

// niceTop rounds a maximum up to 1, 2, 2.5 or 5 x 10^n.
function niceTop(v: number): number {
  if (v <= 0) return 1
  const p = 10 ** Math.floor(Math.log10(v))
  for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return m * p
  return 10 * p
}

// ticks: about four round steps from 0 to at least max; whole numbers
// when integer is set (counts).
function ticks(max: number, integer?: boolean): number[] {
  const raw = Math.max(max, integer ? 1 : 1e-9) / 4
  const p = 10 ** Math.floor(Math.log10(raw))
  let step = p * 10
  for (const m of integer ? [1, 2, 5, 10] : [1, 2, 2.5, 5, 10]) {
    if (m * p >= raw) {
      step = m * p
      break
    }
  }
  if (integer) step = Math.max(1, Math.round(step))
  const n = Math.max(1, Math.ceil(max / step))
  return Array.from({ length: n + 1 }, (_, i) => i * step)
}

// useWidth: the element's width in CSS pixels, so SVG text stays at its
// real size instead of scaling with a viewBox.
function useWidth(fallback: number) {
  const ref = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(fallback)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const ro = new ResizeObserver((es) => setW(Math.max(280, Math.round(es[0].contentRect.width))))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  return [ref, w] as const
}

// ColumnChart: categories along the x axis (usually time), one column per
// series side by side, or stacked. values[s][c] is series s at category c.
export function ColumnChart({ categories, series, values, stacked, format, label, catLabel, height = 220, line, integer }: {
  categories: string[]
  series: Series[]
  values: number[][]
  stacked?: boolean
  format: (v: number) => string
  label: string
  catLabel?: (c: string) => string
  height?: number
  // line: an extra series drawn as a line over the columns (e.g. capacity)
  line?: { label: string; values: number[]; color?: string }
  integer?: boolean
}) {
  const [hover, setHover] = useState<number | null>(null)
  const [box, W] = useWidth(720)
  const H = height
  const M = { l: 56, r: 12, t: 10, b: 30 }
  const n = categories.length
  const totals = categories.map((_, c) => (stacked ? series.reduce((a, _s, i) => a + Math.max(0, values[i][c] ?? 0), 0) : Math.max(0, ...series.map((_s, i) => values[i][c] ?? 0))))
  const ts = ticks(Math.max(0, ...totals, ...(line ? line.values : [0])), integer)
  const top = ts[ts.length - 1]
  const y = (v: number) => H - M.b - (v / top) * (H - M.t - M.b)
  const slot = (W - M.l - M.r) / n
  const groupW = Math.min(slot * 0.8, stacked ? 36 : 18 * series.length + 4)
  const bw = stacked ? groupW : Math.max(2, (groupW - 2 * (series.length - 1)) / series.length)
  const x0 = (c: number) => M.l + slot * c + (slot - groupW) / 2
  const every = Math.max(1, Math.ceil(n / Math.max(2, Math.floor((W - M.l) / 56))))
  const cl = catLabel ?? ((c: string) => c)
  const tipLeft = hover === null ? 0 : ((M.l + slot * (hover + 0.5)) / W) * 100
  return (
    <div className="viz-chart" ref={box}>
      <Legend series={line ? [...series, { key: '_line', label: line.label, color: line.color ?? 'var(--text-muted)' }] : series} />
      <svg width={W} height={H} viewBox={`0 0 ${W} ${H}`} role="img" aria-label={label} onPointerLeave={() => setHover(null)}>
        {ts.map((v) => (
          <g key={v}>
            <line className="grid-line" x1={M.l} x2={W - M.r} y1={y(v)} y2={y(v)} />
            <text className="axis" x={M.l - 6} y={y(v) + 4} textAnchor="end">
              {format(v)}
            </text>
          </g>
        ))}
        {categories.map((c, ci) => {
          let acc = 0
          return (
            <g key={c}>
              {hover === ci && <rect x={M.l + slot * ci} y={M.t} width={slot} height={H - M.t - M.b} className="viz-hover" />}
              {series.map((s, si) => {
                const v = Math.max(0, values[si][ci] ?? 0)
                if (v === 0) return null
                const x = stacked ? x0(ci) : x0(ci) + si * (bw + 2)
                const yTop = stacked ? y(acc + v) : y(v)
                const yBot = stacked ? y(acc) : y(0)
                acc += v
                // 2px surface gap between stacked segments.
                const h = Math.max(1, yBot - yTop - (stacked && acc - v > 0 ? 2 : 0))
                return <rect key={s.key} x={x} y={yTop} width={bw} height={h} fill={s.color} rx={Math.min(3, bw / 3)} />
              })}
              {ci % every === 0 && (
                <text className="axis" x={M.l + slot * (ci + 0.5)} y={H - 10} textAnchor="middle">
                  {cl(c)}
                </text>
              )}
              <rect x={M.l + slot * ci} y={M.t} width={slot} height={H - M.t - M.b} fill="transparent" onPointerEnter={() => setHover(ci)} onPointerDown={() => setHover(ci)} />
            </g>
          )
        })}
        {line && (
          <path
            d={line.values.map((v, i) => `${i ? 'L' : 'M'}${M.l + slot * (i + 0.5)},${y(v)}`).join('')}
            fill="none"
            stroke={line.color ?? 'var(--text-muted)'}
            strokeWidth={2}
            strokeDasharray="5 4"
            pointerEvents="none"
          />
        )}
        <line className="viz-base" x1={M.l} x2={W - M.r} y1={y(0)} y2={y(0)} />
      </svg>
      {hover !== null && n > 0 && (
        <div className="viz-tip" style={{ left: `${tipLeft}%` }}>
          <b>{cl(categories[hover])}</b>
          {series.map((s, si) => (
            <div key={s.key}>
              <i style={{ background: s.color }} />
              {s.label}: {format(values[si][hover] ?? 0)}
            </div>
          ))}
          {line && (
            <div>
              <i style={{ background: line.color ?? 'var(--text-muted)' }} />
              {line.label}: {format(line.values[hover] ?? 0)}
            </div>
          )}
        </div>
      )}
    </div>
  )
}

// BarList: one row per entity with horizontal bars (one per series), the
// label on the left and the value on the right. max fixes the scale (e.g.
// 100 for percentages); mark draws a reference line (e.g. a threshold).
export type BarRow = { key: string; label: ReactNode; values: (number | null)[]; note?: ReactNode; title?: string }

export function BarList({ rows, series, format, max, mark, label, stacked }: {
  rows: BarRow[]
  series: Series[]
  format: (v: number) => string
  max?: number
  mark?: { value: number; label: string }
  label: string
  stacked?: boolean
}) {
  const top = max ?? niceTop(Math.max(1, ...rows.map((r) => (stacked ? r.values.reduce<number>((a, v) => a + Math.max(0, v ?? 0), 0) : Math.max(0, ...r.values.map((v) => v ?? 0))))))
  const w = (v: number | null) => `${Math.max(0, Math.min(100, ((v ?? 0) / top) * 100))}%`
  return (
    <div className="viz-bars" role="table" aria-label={label}>
      <Legend series={series} />
      {rows.map((r) => (
        <div key={r.key} className="viz-bar-row" role="row" title={r.title}>
          <div className="viz-bar-label" role="rowheader">
            {r.label}
          </div>
          <div className="viz-bar-track" role="cell">
            {stacked ? (
              <div className="viz-bar-stack">
                {r.values.map((v, i) =>
                  v ? <i key={series[i].key} style={{ width: w(v), background: series[i].color }} title={`${series[i].label}: ${format(v)}`} /> : null,
                )}
              </div>
            ) : (
              r.values.map((v, i) => (
                <div key={series[i].key} className="viz-bar" title={`${series[i].label}: ${v === null ? '—' : format(v)}`}>
                  {v ? <i style={{ width: w(v), background: series[i].color }} /> : null}
                </div>
              ))
            )}
            {mark && <span className="viz-mark" style={{ left: w(mark.value) }} title={mark.label} />}
          </div>
          <div className="viz-bar-value" role="cell">
            {r.note ?? (stacked ? format(r.values.reduce<number>((a, v) => a + (v ?? 0), 0)) : r.values.map((v) => (v === null ? '—' : format(v))).join(' / '))}
          </div>
        </div>
      ))}
    </div>
  )
}

// Donut: parts of a whole (at most five slices plus the rest), with the
// total in the middle and a legend carrying the values.
export function Donut({ parts, format, label, center }: { parts: { key: string; label: string; value: number; color: string }[]; format: (v: number) => string; label: string; center?: ReactNode }) {
  const total = parts.reduce((a, p) => a + Math.max(0, p.value), 0)
  const R = 60
  const r = 40
  const pt = (rad: number, a: number) => `${70 + rad * Math.cos(a)},${70 + rad * Math.sin(a)}`
  const shown = parts.filter((p) => p.value > 0)
  const starts = shown.map((_, i) => -Math.PI / 2 + (total ? (shown.slice(0, i).reduce((s, p) => s + p.value, 0) / total) * Math.PI * 2 : 0))
  const arcs = shown.map((p, i) => {
    const a0 = starts[i]
    const a1 = a0 + (total ? (p.value / total) * Math.PI * 2 : 0)
    const large = a1 - a0 > Math.PI ? 1 : 0
    // A full circle is drawn as two halves so the arc renders.
    const d =
      a1 - a0 >= Math.PI * 2 - 1e-6
        ? `M${pt(R, a0)}A${R},${R} 0 1 1 ${pt(R, a0 + Math.PI)}A${R},${R} 0 1 1 ${pt(R, a0)}M${pt(r, a0)}A${r},${r} 0 1 0 ${pt(r, a0 + Math.PI)}A${r},${r} 0 1 0 ${pt(r, a0)}Z`
        : `M${pt(R, a0)}A${R},${R} 0 ${large} 1 ${pt(R, a1)}L${pt(r, a1)}A${r},${r} 0 ${large} 0 ${pt(r, a0)}Z`
    return { ...p, d }
  })
  return (
    <div className="viz-donut">
      <svg viewBox="0 0 140 140" role="img" aria-label={label}>
        {total === 0 && <circle cx={70} cy={70} r={50} fill="none" stroke="var(--border)" strokeWidth={20} />}
        {arcs.map((p) => (
          <path key={p.key} d={p.d} fill={p.color} stroke="var(--bg)" strokeWidth={2} fillRule="evenodd">
            <title>{`${p.label}: ${format(p.value)}`}</title>
          </path>
        ))}
        <text x={70} y={76} textAnchor="middle" className="viz-donut-center">
          {center ?? format(total)}
        </text>
      </svg>
      <ul>
        {parts.map((p) => (
          <li key={p.key}>
            <i style={{ background: p.color }} />
            {p.label}
            <b>{format(p.value)}</b>
          </li>
        ))}
      </ul>
    </div>
  )
}
