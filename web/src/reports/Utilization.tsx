import { useEffect, useState } from 'react'
import { api, type CapacityReport } from '../api'
import { num, t, pct, dmy } from '../i18n'
import { BarList, ColumnChart, Tiles } from '../charts'
import ExportButton from '../ExportButton'
import { PrintReport } from '../PrintDialog'
import { sheet } from '../xlsx'

// Resource utilisation (FR-702, ADR 0038): the capacity report (ADR 0025)
// as charts. Weekly planned load against capacity for the whole team, and
// each person's load over the period. Admin / PMO see everyone, others
// their own row.

function h(v: number): string {
  return num(v, 1)
}

function monday(): string {
  const d = new Date()
  d.setDate(d.getDate() - ((d.getDay() + 6) % 7))
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

export default function Utilization() {
  const [from, setFrom] = useState(monday)
  const [weeks, setWeeks] = useState(12)
  const [data, setData] = useState<CapacityReport | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<CapacityReport>('GET', `/capacity?from=${from}&weeks=${weeks}`)
      .then((r) => {
        setData(r)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }, [from, weeks])

  const rows = data?.rows ?? []
  const cap = (data?.weeks ?? []).map((_, i) => rows.reduce((a, r) => a + r.weeks[i].capacity_hours, 0))
  const load = (data?.weeks ?? []).map((_, i) => rows.reduce((a, r) => a + r.weeks[i].load_hours, 0))
  const totalCap = cap.reduce((a, v) => a + v, 0)
  const totalLoad = load.reduce((a, v) => a + v, 0)
  const over = rows.filter((r) => r.overloaded_weeks > 0).length
  const idle = rows.filter((r) => r.capacity_hours > 0 && (r.load_pct ?? 0) < 50).length

  const body = data && rows.length > 0 && (
    <div className="viz">
      <Tiles
        items={[
          { k: t('Kapasite'), v: t('{hours} sa', { hours: h(totalCap) }) },
          { k: t('Planlanan yük'), v: t('{hours} sa', { hours: h(totalLoad) }) },
          { k: t('Kullanım'), v: totalCap ? pct(Math.round((totalLoad / totalCap) * 100)) : '—', tone: totalCap && totalLoad > totalCap ? 'red' : undefined },
          { k: t('Aşırı yüklenen kişi'), v: over, tone: over > 0 ? 'red' : undefined, s: t('en az bir hafta %100 üstü') },
          { k: t('Az yüklenen kişi'), v: idle, s: t('dönem boyunca %50 altı') },
        ]}
      />
      <div className="viz-card">
        <h3>{t('Haftalık yük ve kapasite')}</h3>
        <ColumnChart
          label={t('Haftalık yük ve kapasite')}
          categories={data.weeks}
          catLabel={(c) => dmy(c).slice(0, 5)}
          series={[{ key: 'load', label: t('Planlanan yük'), color: 'var(--series-1)' }]}
          values={[load]}
          line={{ label: t('Kapasite'), values: cap }}
          format={h}
        />
      </div>
      <div className="viz-card" style={{ marginTop: 16 }}>
        <h3>{t('Kişi bazında kullanım')}</h3>
        <BarList
          label={t('Kişi bazında kullanım yüzdesi')}
          series={[{ key: 'pct', label: t('Kullanım'), color: 'var(--series-1)' }]}
          max={Math.max(100, ...rows.map((r) => r.load_pct ?? 0))}
          mark={{ value: 100, label: t('Kapasite') }}
          format={(v) => pct(Math.round(v))}
          rows={[...rows]
            .sort((a, b) => (b.load_pct ?? 0) - (a.load_pct ?? 0))
            .map((r) => ({
              key: r.resource_id,
              label: r.name,
              values: [r.load_pct],
              note: `${r.load_pct === null ? '—' : pct(Math.round(r.load_pct))} · ${t('{load} / {cap} sa', { load: h(r.load_hours), cap: h(r.capacity_hours) })}`,
            }))}
        />
      </div>
    </div>
  )
  const exportSheets = () => [
    sheet(t('Kaynak kullanımı'), [
      { label: t('Kaynak'), width: 28, value: (r) => r.name },
      { label: t('Kaynak rolü'), width: 22, value: (r) => r.role_name },
      { label: t('Departman'), value: (r) => r.department },
      { label: t('Kapasite (sa)'), kind: 'num', value: (r) => r.capacity_hours },
      { label: t('Planlanan yük (sa)'), kind: 'num', width: 18, value: (r) => r.load_hours },
      { label: t('Kullanım'), kind: 'pct', value: (r) => r.load_pct },
      { label: t('Aşırı yüklü hafta'), kind: 'int', width: 18, value: (r) => r.overloaded_weeks },
      { label: t('Tarihsiz (sa)'), kind: 'num', value: (r) => r.unscheduled_hours },
    ], rows),
    sheet(t('Haftalık yük'), [
      { label: t('Kaynak'), width: 28, value: (x) => x.r.name },
      { label: t('Hafta'), kind: 'date', value: (x) => x.week },
      { label: t('Kapasite (sa)'), kind: 'num', value: (x) => x.w.capacity_hours },
      { label: t('Planlanan yük (sa)'), kind: 'num', width: 18, value: (x) => x.w.load_hours },
      { label: t('Kullanım'), kind: 'pct', value: (x) => x.w.load_pct },
      { label: t('İzin (sa)'), kind: 'num', value: (x) => x.w.leave_hours },
    ], rows.flatMap((r) => r.weeks.map((w, i) => ({ r, w, week: data?.weeks[i] })))),
  ]

  return (
    <section>
      <div className="inline-form">
        <label className="small">
          {t('Başlangıç')}{' '}<input type="date" value={from} onChange={(e) => e.target.value && setFrom(e.target.value)} style={{ minWidth: 0 }} />
        </label>
        <select aria-label={t('Süre')} value={weeks} onChange={(e) => setWeeks(Number(e.target.value))}>
          {[4, 8, 12, 26].map((w) => (
            <option key={w} value={w}>
              {t('{weeks} hafta', { weeks: w })}
            </option>
          ))}
        </select>
        <span className="tools">
          <ExportButton name={t('kaynak-kullanimi')} disabled={rows.length === 0} sheets={exportSheets} />
          <PrintReport title={t('Kaynak kullanım raporu')} subtitle={data ? `${dmy(data.from)} – ${dmy(data.to)}` : undefined} disabled={rows.length === 0}>
            {body}
          </PrintReport>
        </span>
      </div>
      {error && <p className="error">{error}</p>}
      {data && rows.length === 0 && <p className="muted">{t('Kaynak yok.')}</p>}
      {body}
    </section>
  )
}
