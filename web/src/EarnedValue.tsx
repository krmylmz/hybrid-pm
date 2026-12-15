import { useCallback, useEffect, useMemo, useState, type PointerEvent } from 'react'
import { api, ApiError, money, type Baseline, type EarnedValue as EV, type EVPoint } from './api'

const today = () => new Date().toISOString().slice(0, 10)
const idx = (v: number | null) => (v === null ? '—' : v.toLocaleString('tr-TR', { minimumFractionDigits: 2, maximumFractionDigits: 2 }))

// Earned value against a costed baseline (FR-607) with its S-curve (FR-805).
// Percent complete is edited here; EV has no history yet, so the curve shows
// PV over the plan, AC up to the status date and EV as one point.
export default function EarnedValue({ projectKey, canWrite }: { projectKey: string; canWrite: boolean }) {
  const [baselines, setBaselines] = useState<Baseline[]>([])
  const [baselineID, setBaselineID] = useState('')
  const [date, setDate] = useState(today)
  const [ev, setEv] = useState<EV | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: Baseline[] }>('GET', `/projects/${projectKey}/baselines`)
      .then((r) => setBaselines(r.items.filter((b) => b.currency !== null)))
      .catch(() => setBaselines([]))
  }, [projectKey])

  const load = useCallback(() => {
    const q = new URLSearchParams({ date })
    if (baselineID) q.set('baseline', baselineID)
    api<EV>('GET', `/projects/${projectKey}/earned-value?${q}`)
      .then((r) => {
        setEv(r)
        setError(null)
      })
      .catch((e: unknown) => {
        setEv(null)
        if (e instanceof ApiError && e.field === 'baseline') setError('Kazanılmış değer için maliyetli bir baseline gerekir: Gantt sekmesinden baseline alın.')
        else setError(e instanceof Error ? e.message : String(e))
      })
  }, [projectKey, baselineID, date])
  useEffect(load, [load])

  async function setPercent(id: string, value: string) {
    const n = value === '' ? null : Math.round(Number(value))
    try {
      await api('PATCH', `/work-items/${id}`, { percent_complete: n })
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  const cur = ev?.currency
  return (
    <div className="ev-root">
      <div className="inline-form">
        <select aria-label="Baseline" value={baselineID} onChange={(e) => setBaselineID(e.target.value)}>
          <option value="">En yeni maliyetli baseline</option>
          {baselines.map((b) => (
            <option key={b.id} value={b.id}>
              {b.name} · {b.created_at.slice(0, 10)}
            </option>
          ))}
        </select>
        <label className="muted">
          Durum tarihi <input type="date" value={date} onChange={(e) => e.target.value && setDate(e.target.value)} />
        </label>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {ev && (
        <>
          <div className="ev-tiles">
            <Tile k="BAC (bütçe)" v={money(ev.bac, cur)} s={`baseline: ${ev.baseline.name}`} />
            <Tile k="PV (planlanan değer)" v={money(ev.pv, cur)} s={`%${idx(ev.percent_planned)} planlanan`} />
            <Tile k="EV (kazanılmış değer)" v={money(ev.ev, cur)} s={`%${idx(ev.percent_complete)} tamamlandı`} />
            <Tile k="AC (gerçekleşen)" v={money(ev.ac, cur)} s="onaylı zaman girişleri" />
            <Tile k="SV / SPI" v={money(ev.sv, cur)} s={`SPI ${idx(ev.spi)}${ev.spi !== null ? (ev.spi < 1 ? ' · gecikmede' : ' · planda/önde') : ''}`} />
            <Tile k="CV / CPI" v={money(ev.cv, cur)} s={`CPI ${idx(ev.cpi)}${ev.cpi !== null ? (ev.cpi < 1 ? ' · bütçe aşımında' : ' · bütçe içinde') : ''}`} />
            <Tile k="EAC (tahmini bitiş maliyeti)" v={ev.eac === null ? '—' : money(ev.eac, cur)} s={`ETC ${ev.etc === null ? '—' : money(ev.etc, cur)}`} />
            <Tile k="VAC / TCPI" v={ev.vac === null ? '—' : money(ev.vac, cur)} s={`TCPI ${idx(ev.tcpi)}`} />
          </div>
          {ev.warnings?.map((w) => (
            <p key={w} className="muted">
              ⚠ {w}
            </p>
          ))}
          <SCurve series={ev.series} currency={ev.currency} />
          <details>
            <summary className="muted">S-eğrisi verisi (tablo)</summary>
            <table className="grid">
              <thead>
                <tr>
                  <th>Tarih</th>
                  <th>PV</th>
                  <th>AC</th>
                  <th>EV</th>
                </tr>
              </thead>
              <tbody>
                {ev.series.map((p) => (
                  <tr key={p.date}>
                    <td>{p.date}</td>
                    <td>{money(p.pv)}</td>
                    <td>{money(p.ac)}</td>
                    <td>{money(p.ev)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </details>
          <h3>İş kalemleri</h3>
          <table className="grid">
            <thead>
              <tr>
                <th>WBS</th>
                <th>Anahtar</th>
                <th>Başlık</th>
                <th>Baseline</th>
                <th>Tamamlanma %</th>
                <th>BAC</th>
                <th>PV</th>
                <th>EV</th>
                <th>AC</th>
              </tr>
            </thead>
            <tbody>
              {ev.items.map((it) => (
                <tr key={it.id}>
                  <td>{it.wbs}</td>
                  <td>{it.key || '(silindi)'}</td>
                  <td>{it.title}</td>
                  <td>{it.in_baseline ? `${it.baseline_start} – ${it.baseline_finish}` : 'baseline dışı'}</td>
                  <td>
                    {canWrite && it.key ? (
                      <input
                        aria-label={`${it.key} tamamlanma yüzdesi`}
                        type="number"
                        min="0"
                        max="100"
                        size={4}
                        defaultValue={it.percent_complete}
                        key={`${it.id}-${it.percent_complete}`}
                        onBlur={(e) => e.target.value !== String(it.percent_complete) && void setPercent(it.id, e.target.value)}
                      />
                    ) : (
                      it.percent_complete
                    )}
                  </td>
                  <td>{money(it.bac)}</td>
                  <td>{money(it.pv)}</td>
                  <td>{money(it.ev)}</td>
                  <td>{money(it.ac)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="muted">Tamamlanma yüzdesi girilmemiş öğe, durumu "done" ise %100, değilse %0 sayılır. Baseline'dan sonra eklenen işin bütçesi olmadığı için kazanılmış değeri de yoktur.</p>
        </>
      )}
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
const M = { l: 72, r: 48, t: 12, b: 28 }

// S-curve: PV and AC as lines, EV as one marker at the status date.
function SCurve({ series, currency }: { series: EVPoint[]; currency: string }) {
  const [hover, setHover] = useState<number | null>(null)
  const geo = useMemo(() => {
    if (series.length < 2) return null
    const t = (d: string) => Date.parse(d)
    const t0 = t(series[0].date)
    const t1 = t(series[series.length - 1].date)
    const top = Math.max(1, ...series.map((p) => Math.max(p.pv, p.ac ?? 0, p.ev ?? 0)))
    const x = (d: string) => M.l + ((t(d) - t0) / Math.max(1, t1 - t0)) * (W - M.l - M.r)
    const y = (v: number) => H - M.b - (v / top) * (H - M.t - M.b)
    const path = (pts: [number, number][]) => pts.map(([a, b], i) => `${i ? 'L' : 'M'}${a.toFixed(1)},${b.toFixed(1)}`).join('')
    const pv = path(series.map((p) => [x(p.date), y(p.pv)]))
    const acPts = series.filter((p) => p.ac !== null)
    const ac = acPts.length > 1 ? path(acPts.map((p) => [x(p.date), y(p.ac!)])) : ''
    const evPt = series.find((p) => p.ev !== null)
    const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => f * top)
    return { x, y, pv, ac, acLast: acPts[acPts.length - 1], evPt, ticks, last: series[series.length - 1] }
  }, [series])
  if (!geo) return null

  function onMove(e: PointerEvent<SVGSVGElement>) {
    const r = e.currentTarget.getBoundingClientRect()
    const px = ((e.clientX - r.left) / r.width) * W
    let best = 0
    series.forEach((p, i) => {
      if (Math.abs(geo!.x(p.date) - px) < Math.abs(geo!.x(series[best].date) - px)) best = i
    })
    setHover(best)
  }
  const hp = hover === null ? null : series[hover]

  return (
    <div className="ev-chart">
      <div className="ev-legend" aria-hidden="true">
        <span>
          <i style={{ background: 'var(--series-1)' }} />
          PV planlanan
        </span>
        <span>
          <i style={{ background: 'var(--series-2)' }} />
          AC gerçekleşen
        </span>
        <span>
          <i style={{ background: 'var(--series-3)', height: 8, width: 8, borderRadius: 4 }} />
          EV kazanılmış (durum tarihi)
        </span>
      </div>
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`S-eğrisi, ${currency}`} onPointerMove={onMove} onPointerLeave={() => setHover(null)}>
        {geo.ticks.map((v) => (
          <g key={v}>
            <line className="grid-line" x1={M.l} x2={W - M.r} y1={geo.y(v)} y2={geo.y(v)} />
            <text className="axis" x={M.l - 6} y={geo.y(v) + 4} textAnchor="end">
              {Math.round(v).toLocaleString('tr-TR')}
            </text>
          </g>
        ))}
        <text className="axis" x={M.l} y={H - 8}>
          {series[0].date}
        </text>
        <text className="axis" x={W - M.r} y={H - 8} textAnchor="end">
          {geo.last.date}
        </text>
        <path d={geo.pv} fill="none" stroke="var(--series-1)" strokeWidth={2} strokeLinejoin="round" />
        {geo.ac && <path d={geo.ac} fill="none" stroke="var(--series-2)" strokeWidth={2} strokeLinejoin="round" />}
        <text className="lbl" x={W - M.r + 4} y={geo.y(geo.last.pv) + 4}>
          PV
        </text>
        {geo.acLast && geo.acLast.ac !== null && (
          <text className="lbl" x={geo.x(geo.acLast.date) + 6} y={geo.y(geo.acLast.ac) + 4}>
            AC
          </text>
        )}
        {geo.evPt && geo.evPt.ev !== null && (
          <circle cx={geo.x(geo.evPt.date)} cy={geo.y(geo.evPt.ev)} r={5} fill="var(--series-3)" stroke="var(--bg)" strokeWidth={2} />
        )}
        {hp && <line x1={geo.x(hp.date)} x2={geo.x(hp.date)} y1={M.t} y2={H - M.b} stroke="var(--text-muted)" strokeWidth={1} strokeDasharray="3 3" />}
      </svg>
      {hp && (
        <div className="ev-tip" style={{ left: `${(Math.min(geo.x(hp.date), W - 180) / W) * 100}%`, top: 24 }}>
          <div>{hp.date}</div>
          <div>
            <b>{money(hp.pv, currency)}</b> PV
          </div>
          {hp.ac !== null && (
            <div>
              <b>{money(hp.ac, currency)}</b> AC
            </div>
          )}
          {hp.ev !== null && (
            <div>
              <b>{money(hp.ev, currency)}</b> EV
            </div>
          )}
        </div>
      )}
    </div>
  )
}
