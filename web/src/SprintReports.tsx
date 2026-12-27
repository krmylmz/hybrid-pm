import { useEffect, useMemo, useState, type PointerEvent } from 'react'
import { api, type Sprint, type SprintDay, type SprintReport, type Velocity } from './api'
import { t, locale } from './i18n'

type Chart = 'burndown' | 'burnup' | 'hours'
const STATE_LABEL = { planned: t('planlandı'), active: t('aktif'), closed: t('kapandı') }
const n = (v: number | null | undefined) => (v === null || v === undefined ? '—' : v.toLocaleString(locale))

// Sprint reports (FR-803): burn-down (points or hours), burn-up and
// velocity. Points and hours are separate series (ADR 0004).
export default function SprintReports({ projectKey }: { projectKey: string }) {
  const [sprints, setSprints] = useState<Sprint[]>([])
  const [sel, setSel] = useState('')
  const [rep, setRep] = useState<SprintReport | null>(null)
  const [vel, setVel] = useState<Velocity | null>(null)
  const [chart, setChart] = useState<Chart>('burndown')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: Sprint[] }>('GET', `/projects/${projectKey}/sprints`)
      .then((r) => {
        setSprints(r.items)
        const first = r.items.find((s) => s.state === 'active') ?? r.items.find((s) => s.state === 'closed') ?? r.items[0]
        if (first) setSel(first.id)
      })
      .catch((e: Error) => setError(e.message))
    api<Velocity>('GET', `/projects/${projectKey}/velocity`)
      .then(setVel)
      .catch(() => setVel(null))
  }, [projectKey])
  useEffect(() => {
    if (!sel) return
    api<SprintReport>('GET', `/sprints/${sel}/report`)
      .then(setRep)
      .catch((e: Error) => setError(e.message))
  }, [sel])

  if (error) return <p className="error" role="alert">{error}</p>
  if (sprints.length === 0) return <p className="muted">{t('Henüz sprint yok. Backlog sekmesinden sprint oluşturun.')}</p>
  const s = rep?.sprint

  return (
    <div className="ev-root">
      <div className="inline-form">
        <select aria-label={t('Sprint')} value={sel} onChange={(e) => setSel(e.target.value)}>
          {sprints.map((x) => (
            <option key={x.id} value={x.id}>
              {x.name} ({STATE_LABEL[x.state]}, {x.start_date} – {x.end_date})
            </option>
          ))}
        </select>
        <div className="tabs compact" role="tablist">
          {(
            [
              ['burndown', t('Burn-down (SP)')],
              ['hours', t('Burn-down (saat)')],
              ['burnup', t('Burn-up')],
            ] as const
          ).map(([k, label]) => (
            <button key={k} role="tab" aria-selected={chart === k} className={chart === k ? 'active' : ''} onClick={() => setChart(k)}>
              {label}
            </button>
          ))}
        </div>
      </div>
      {rep && s && (
        <>
          <div className="ev-tiles">
            <Tile k={t('Taahhüt')} v={t('{n} SP', { n: n(s.committed_points ?? s.points) })} s={t('{n} sa tahmin', { n: n(s.committed_hours ?? s.hours) })} />
            <Tile k={t('Tamamlanan')} v={t('{n} SP', { n: n(s.state === 'closed' ? s.completed_points : s.done_points) })} s={t('{done_items} / {items} iş', { done_items: s.done_items, items: s.items })} />
            <Tile k={t('Kapsam değişimi')} v={t('{v}{added_points} SP', { v: rep.added_points > 0 ? '+' : '', added_points: n(rep.added_points) })} s={t('başlangıçtan bu yana')} />
            <Tile k={t('Kalan efor')} v={t('{remaining} sa', { remaining: n(s.remaining) })} s={t('bitmemiş işlerin kalan saati')} />
            {s.goal && <Tile k={t('Sprint hedefi')} v="" s={s.goal} />}
          </div>
          {rep.warnings?.map((w) => (
            <p key={w} className="muted">
              ⚠ {w}
            </p>
          ))}
          <Burn days={rep.days} chart={chart} />
          <details>
            <summary className="muted">{t('Günlük veri (tablo)')}</summary>
            <table className="grid">
              <thead>
                <tr>
                  <th>{t('Tarih')}</th>
                  <th>{t('İdeal SP')}</th>
                  <th>{t('Kapsam SP')}</th>
                  <th>{t('Biten SP')}</th>
                  <th>{t('Kalan SP')}</th>
                  <th>{t('Kalan saat')}</th>
                </tr>
              </thead>
              <tbody>
                {rep.days.map((d) => (
                  <tr key={d.date} className={d.working ? '' : 'muted'}>
                    <td>{d.date}</td>
                    <td>{n(d.ideal_points)}</td>
                    <td>{n(d.scope_points)}</td>
                    <td>{n(d.done_points)}</td>
                    <td>{n(d.remaining_points)}</td>
                    <td>{n(d.remaining_hours)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </details>
        </>
      )}
      <h3>{t('Velocity')}</h3>
      {vel && vel.sprints.length > 0 ? <VelocityChart v={vel} /> : <p className="muted">{t('Velocity için en az bir kapanmış sprint gerekir.')}</p>}
    </div>
  )
}

function Tile({ k, v, s }: { k: string; v: string; s: string }) {
  return (
    <div className="ev-tile">
      <div className="k">{k}</div>
      <div className="v">{v}</div>
      <div className="s">{s}</div>
    </div>
  )
}

const W = 760
const H = 260
const M = { l: 48, r: 72, t: 12, b: 28 }

type Line = { key: string; label: string; color: string; dash?: string; values: (number | null)[] }

function Burn({ days, chart }: { days: SprintDay[]; chart: Chart }) {
  const [hover, setHover] = useState<number | null>(null)
  const lines: Line[] = useMemo(() => {
    if (chart === 'hours')
      return [
        { key: 'ideal', label: t('İdeal'), color: 'var(--text-muted)', dash: '4 4', values: days.map((d) => d.ideal_hours) },
        { key: 'rem', label: t('Kalan saat'), color: 'var(--series-1)', values: days.map((d) => d.remaining_hours) },
      ]
    if (chart === 'burnup')
      return [
        { key: 'scope', label: t('Kapsam'), color: 'var(--series-2)', values: days.map((d) => d.scope_points) },
        { key: 'done', label: t('Biten'), color: 'var(--series-3)', values: days.map((d) => d.done_points) },
      ]
    return [
      { key: 'ideal', label: t('İdeal'), color: 'var(--text-muted)', dash: '4 4', values: days.map((d) => d.ideal_points) },
      { key: 'rem', label: t('Kalan SP'), color: 'var(--series-1)', values: days.map((d) => d.remaining_points) },
    ]
  }, [days, chart])
  if (days.length === 0) return null
  const top = Math.max(1, ...lines.flatMap((l) => l.values.map((v) => v ?? 0)))
  const step = (W - M.l - M.r) / Math.max(1, days.length - 1)
  const x = (i: number) => M.l + i * step
  const y = (v: number) => H - M.b - (v / top) * (H - M.t - M.b)
  const path = (vals: (number | null)[]) => {
    let d = ''
    let pen = false
    vals.forEach((v, i) => {
      if (v === null) {
        pen = false
        return
      }
      d += `${pen ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`
      pen = true
    })
    return d
  }
  const lastIdx = (vals: (number | null)[]) => vals.reduce<number>((a, v, i) => (v === null ? a : i), -1)
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => f * top)

  function onMove(e: PointerEvent<SVGSVGElement>) {
    const r = e.currentTarget.getBoundingClientRect()
    const px = ((e.clientX - r.left) / r.width) * W
    setHover(Math.max(0, Math.min(days.length - 1, Math.round((px - M.l) / step))))
  }

  return (
    <div className="ev-chart">
      <div className="ev-legend" aria-hidden="true">
        {lines.map((l) => (
          <span key={l.key}>
            <i style={{ background: l.color }} />
            {l.label}
          </span>
        ))}
      </div>
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={t('Sprint grafiği')} onPointerMove={onMove} onPointerLeave={() => setHover(null)}>
        {days.map((d, i) => !d.working && <rect key={d.date} className="g-off" x={x(i) - step / 2} y={M.t} width={step} height={H - M.t - M.b} />)}
        {ticks.map((v) => (
          <g key={v}>
            <line className="grid-line" x1={M.l} x2={W - M.r} y1={y(v)} y2={y(v)} />
            <text className="axis" x={M.l - 6} y={y(v) + 4} textAnchor="end">
              {Math.round(v * 10) / 10}
            </text>
          </g>
        ))}
        <text className="axis" x={M.l} y={H - 8}>
          {days[0].date}
        </text>
        <text className="axis" x={W - M.r} y={H - 8} textAnchor="end">
          {days[days.length - 1].date}
        </text>
        {lines.map((l) => {
          const li = lastIdx(l.values)
          return (
            <g key={l.key}>
              <path d={path(l.values)} fill="none" stroke={l.color} strokeWidth={2} strokeDasharray={l.dash} strokeLinejoin="round" />
              {li >= 0 && (
                <text className="lbl" x={x(li) + 6} y={y(l.values[li]!) + 4}>
                  {l.label}
                </text>
              )}
            </g>
          )
        })}
        {hover !== null && <line x1={x(hover)} x2={x(hover)} y1={M.t} y2={H - M.b} stroke="var(--text-muted)" strokeDasharray="3 3" />}
      </svg>
      {hover !== null && (
        <div className="ev-tip" style={{ left: `${(Math.min(x(hover), W - 180) / W) * 100}%`, top: 24 }}>
          <div>{days[hover].date}</div>
          {lines.map((l) => (
            <div key={l.key}>
              <b>{n(l.values[hover])}</b> {l.label}
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

function VelocityChart({ v }: { v: Velocity }) {
  const top = Math.max(1, ...v.sprints.map((s) => Math.max(s.committed_points, s.completed_points)))
  const bw = Math.min(36, (W - M.l - M.r) / v.sprints.length / 2.5)
  const gx = (i: number) => M.l + ((i + 0.5) * (W - M.l - M.r)) / v.sprints.length
  const y = (val: number) => H - M.b - (val / top) * (H - M.t - M.b)
  return (
    <div className="ev-chart">
      <div className="ev-legend" aria-hidden="true">
        <span>
          <i style={{ background: 'var(--series-2)', height: 8 }} />
          {t('Taahhüt')}
        </span>
        <span>
          <i style={{ background: 'var(--series-3)', height: 8 }} />
          {t('Tamamlanan')}
        </span>
        {v.average !== null && <span>{t('Son 3 sprint ortalaması: {average} SP', { average: n(v.average) })}</span>}
      </div>
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={t('Velocity')}>
        {[0, 0.5, 1].map((f) => (
          <g key={f}>
            <line className="grid-line" x1={M.l} x2={W - M.r} y1={y(f * top)} y2={y(f * top)} />
            <text className="axis" x={M.l - 6} y={y(f * top) + 4} textAnchor="end">
              {Math.round(f * top)}
            </text>
          </g>
        ))}
        {v.average !== null && <line x1={M.l} x2={W - M.r} y1={y(v.average)} y2={y(v.average)} stroke="var(--text-muted)" strokeDasharray="4 4" />}
        {v.sprints.map((s, i) => (
          <g key={s.sprint_id}>
            <rect x={gx(i) - bw - 1} y={y(s.committed_points)} width={bw} height={H - M.b - y(s.committed_points)} fill="var(--series-2)" rx={2}>
              <title>{t('{name}: taahhüt {committed_points} SP', { name: s.name, committed_points: s.committed_points })}</title>
            </rect>
            <rect x={gx(i) + 1} y={y(s.completed_points)} width={bw} height={H - M.b - y(s.completed_points)} fill="var(--series-3)" rx={2}>
              <title>{t('{name}: tamamlanan {completed_points} SP', { name: s.name, completed_points: s.completed_points })}</title>
            </rect>
            <text className="axis" x={gx(i)} y={H - 8} textAnchor="middle">
              {s.name}
            </text>
          </g>
        ))}
      </svg>
    </div>
  )
}
