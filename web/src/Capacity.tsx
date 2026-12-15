import { Fragment, useEffect, useState } from 'react'
import { api, type CapacityReport, type CapacityWeek, type Me } from './api'
import { t, locale, pct } from './i18n'

// Resource load heatmap (FR-701, FR-702, ADR 0025): person x week, load from
// assignments in every project against capacity (calendar x daily hours −
// leave). Admin / PMO see everyone; others their own row.

function h(v: number): string {
  return v.toLocaleString(locale, { maximumFractionDigits: 1 })
}

function level(w: { load_hours: number; capacity_hours: number; load_pct: number | null }): string {
  if (w.load_hours === 0) return 'heat-none'
  if (w.load_pct === null) return 'heat-over'
  if (w.load_pct > 120) return 'heat-over'
  if (w.load_pct > 100) return 'heat-high'
  if (w.load_pct >= 70) return 'heat-ok'
  if (w.load_pct > 0) return 'heat-low'
  return 'heat-none'
}

function title(w: CapacityWeek): string {
  return t('Yük {load_hours} sa / kapasite {capacity_hours} sa{v}', { load_hours: h(w.load_hours), capacity_hours: h(w.capacity_hours), v: w.leave_hours ? t(' (izin {hours} sa)', { hours: h(w.leave_hours) }) : '' })
}

export default function Capacity({ me }: { me: Me }) {
  const manager = me.user.role === 'admin' || me.user.role === 'pmo'
  const [from, setFrom] = useState(() => new Date().toISOString().slice(0, 10))
  const [weeks, setWeeks] = useState(12)
  const [data, setData] = useState<CapacityReport | null>(null)
  const [open, setOpen] = useState<Set<string>>(new Set())
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<CapacityReport>('GET', `/capacity?from=${from}&weeks=${weeks}`)
      .then((r) => {
        setData(r)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }, [from, weeks])

  const toggle = (id: string) => {
    const next = new Set(open)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    setOpen(next)
  }

  return (
    <section>
      <p className="muted">
        {t('Kapasite = çalışma takvimi × günlük saat − izinler. Yük = atamalardaki planlanan saatler, işin kaydedilmiş başlangıç–bitiş tarihleri arasındaki iş günlerine eşit dağıtılır.')}{' '}{manager ? '' : t('Yalnızca kendi satırınızı görüyorsunuz.')}
      </p>
      <div className="inline-form">
        <label className="small">
          {t('Başlangıç haftası')}{' '}<input type="date" value={from} onChange={(e) => e.target.value && setFrom(e.target.value)} style={{ minWidth: 0 }} />
        </label>
        <label className="small">
          {t('Süre')}{' '}
          <select value={weeks} onChange={(e) => setWeeks(Number(e.target.value))}>
            {[4, 8, 12, 26].map((n) => (
              <option key={n} value={n}>
                {n}{' '}{t('hafta')}
              </option>
            ))}
          </select>
        </label>
        <span className="heat-legend small">
          <span className="heat-low">{'< ' + pct(70)}</span>
          <span className="heat-ok">%70–100</span>
          <span className="heat-high">%100–120</span>
          <span className="heat-over">{'> ' + pct(120)}</span>
        </span>
      </div>
      {error && <p className="error">{error}</p>}
      {data && data.rows.length === 0 && <p className="muted">{t('Gösterilecek kaynak yok. Kaynaklar sekmesinden kaynak ekleyin.')}</p>}
      {data && data.rows.length > 0 && (
        <div className="heat-wrap">
          <table className="grid heat">
            <thead>
              <tr>
                <th>{t('Kaynak')}</th>
                {data.weeks.map((w) => (
                  <th key={w} className="num" title={t('{w} haftası', { w })}>
                    {w.slice(8)}.{w.slice(5, 7)}
                  </th>
                ))}
                <th className="num">{t('Toplam')}</th>
                <th className="num" title={t('Tarihi olmayan işlerdeki planlanan saat')}>
                  {t('Tarihsiz')}
                </th>
              </tr>
            </thead>
            <tbody>
              {data.rows.map((r) => (
                <Fragment key={r.resource_id}>
                  <tr>
                    <td>
                      <button className="link" onClick={() => toggle(r.resource_id)} aria-expanded={open.has(r.resource_id)} disabled={r.projects.length === 0}>
                        {r.projects.length > 0 ? (open.has(r.resource_id) ? '▾ ' : '▸ ') : ''}
                        {r.name}
                      </button>
                      <span className="muted small">
                        {r.role_name ? ` · ${r.role_name}` : ''}
                        {r.overloaded_weeks > 0 ? t(' · {overloaded_weeks} hafta aşırı yük', { overloaded_weeks: r.overloaded_weeks }) : ''}
                      </span>
                    </td>
                    {r.weeks.map((w, i) => (
                      <td key={i} className={`num heat-cell ${level(w)}`} title={title(w)}>
                        {w.load_hours === 0 ? '–' : w.load_pct === null ? t('{load_hours} sa', { load_hours: h(w.load_hours) }) : pct(Math.round(w.load_pct))}
                      </td>
                    ))}
                    <td className="num">
                      {h(r.load_hours)} / {h(r.capacity_hours)}
                    </td>
                    <td className="num">{r.unscheduled_hours ? h(r.unscheduled_hours) : ''}</td>
                  </tr>
                  {open.has(r.resource_id) &&
                    r.projects.map((p) => (
                      <tr key={p.project_key} className="heat-sub">
                        <td title={p.project_name}>
                          <span className="muted">↳ {p.project_key}</span> {p.project_name}
                        </td>
                        {p.hours.map((v, i) => (
                          <td key={i} className="num small">
                            {v ? h(v) : ''}
                          </td>
                        ))}
                        <td className="num small">{h(p.total)}</td>
                        <td />
                      </tr>
                    ))}
                </Fragment>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
