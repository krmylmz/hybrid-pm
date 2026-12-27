import { useEffect, useState } from 'react'
import { api, type EffortDim, type EffortReport, type Project } from '../api'
import { t, locale, dmy, pct } from '../i18n'
import { BarList, ColumnChart, Tiles } from '../charts'
import ExportButton from '../ExportButton'
import { PrintReport } from '../PrintDialog'
import { sheet } from '../xlsx'

// Effort reports (FR-804, ADR 0027): hours by person, project, item,
// activity, week or month over a date range, with CSV / Excel download
// (FR-807). Admin / PMO see all entries, project managers their projects'
// entries, others their own.

const DIMS: Record<EffortDim, string> = { person: t('Kişi'), project: t('Proje'), item: t('İş'), activity: t('Etkinlik'), week: t('Hafta'), month: t('Ay') }
const SCOPE = { all: t('Tüm kayıtlar'), managed: t('Yönettiğiniz projeler ve kendi kayıtlarınız'), own: t('Yalnızca kendi kayıtlarınız') }
const ACTIVITY: Record<string, string> = { analysis: t('Analiz'), development: t('Geliştirme'), test: t('Test'), meeting: t('Toplantı'), support: t('Destek'), other: t('Diğer') }

function h(v: number): string {
  return v.toLocaleString(locale, { maximumFractionDigits: 2 })
}

function monthStart(): string {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-01`
}

function localToday(): string {
  const d = new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

export default function EffortReport() {
  const [q, setQ] = useState({ from: monthStart(), to: localToday(), by: ['person', 'project', ''] as (EffortDim | '')[], project: '', status: 'all' })
  const [data, setData] = useState<EffortReport | null>(null)
  const [projects, setProjects] = useState<Project[]>([])
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: Project[] }>('GET', '/projects')
      .then((r) => setProjects(r.items))
      .catch(() => setProjects([]))
  }, [])

  const by = q.by.filter((d): d is EffortDim => d !== '')
  const params = new URLSearchParams({ from: q.from, to: q.to, by: by.join(','), status: q.status })
  if (q.project) params.set('project', q.project)
  const qs = params.toString()

  useEffect(() => {
    if (by.length === 0) return
    api<EffortReport>('GET', `/reports/effort?${qs}`)
      .then((r) => {
        setData(r)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [qs])

  const setBy = (i: number, v: EffortDim | '') => {
    const next = [...q.by]
    next[i] = v
    setQ({ ...q, by: next })
  }
  const label = (d: EffortDim, v: string) => (d === 'activity' ? (ACTIVITY[v] ?? v) : v)

  const body = data && (
    <>
      <p className="muted small">
        {SCOPE[data.scope]}{' '}{t('· toplam {hours} saat ({approved_hours} onaylı, {billable_hours} faturalanır)', { hours: h(data.hours), approved_hours: h(data.approved_hours), billable_hours: h(data.billable_hours) })}
      </p>
      {data.rows.length > 0 && <EffortCharts data={data} label={label} />}
      {data.rows.length === 0 ? (
        <p className="muted">{t('Bu aralıkta kayıt yok.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              {data.by.map((d) => (
                <th key={d}>{DIMS[d]}</th>
              ))}
              <th className="num">{t('Saat')}</th>
              <th className="num">{t('Onaylı')}</th>
              <th className="num">{t('Faturalanır')}</th>
              <th className="num">{t('Kayıt')}</th>
              <th style={{ width: '20%' }} />
            </tr>
          </thead>
          <tbody>
            {data.rows.map((r, i) => (
              <tr key={i}>
                {r.labels.map((l, j) => (
                  <td key={j}>{j > 0 || i === 0 || data.rows[i - 1].labels[0] !== l ? label(data.by[j], l) : ''}</td>
                ))}
                <td className="num">{h(r.hours)}</td>
                <td className="num">{h(r.approved_hours)}</td>
                <td className="num">{h(r.billable_hours)}</td>
                <td className="num">{r.entries}</td>
                <td>
                  <div className="dash-bar" aria-hidden>
                    <i style={{ width: `${data.hours ? (r.hours / Math.max(...data.rows.map((x) => x.hours))) * 100 : 0}%` }} />
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  )
  const exportSheets = (d: EffortReport) => [
    sheet(t('Efor'), [
      ...d.by.map((dim, i) => ({ label: DIMS[dim], width: 28, value: (r: EffortReport['rows'][number]) => label(dim, r.labels[i]) })),
      { label: t('Saat'), kind: 'num', value: (r) => r.hours },
      { label: t('Onaylı'), kind: 'num', value: (r) => r.approved_hours },
      { label: t('Faturalanır'), kind: 'num', value: (r) => r.billable_hours },
      { label: t('Kayıt'), kind: 'int', value: (r) => r.entries },
    ], d.rows),
  ]
  const project = projects.find((p) => p.key === q.project)

  return (
    <section>
      <div className="inline-form">
        <label className="small">
          {t('Başlangıç')}{' '}<input type="date" value={q.from} onChange={(e) => e.target.value && setQ({ ...q, from: e.target.value })} style={{ minWidth: 0 }} />
        </label>
        <label className="small">
          {t('Bitiş')}{' '}<input type="date" value={q.to} onChange={(e) => e.target.value && setQ({ ...q, to: e.target.value })} style={{ minWidth: 0 }} />
        </label>
        {[0, 1, 2].map((i) => (
          <label key={i} className="small">
            {i === 0 ? t('Grupla') : t('sonra')}{' '}
            <select aria-label={t('Grup {v}', { v: i + 1 })} value={q.by[i]} onChange={(e) => setBy(i, e.target.value as EffortDim | '')}>
              {i > 0 && <option value="">—</option>}
              {(Object.keys(DIMS) as EffortDim[])
                .filter((d) => d === q.by[i] || !q.by.includes(d))
                .map((d) => (
                  <option key={d} value={d}>
                    {DIMS[d]}
                  </option>
                ))}
            </select>
          </label>
        ))}
        <select aria-label={t('Proje')} value={q.project} onChange={(e) => setQ({ ...q, project: e.target.value })}>
          <option value="">{t('Tüm projeler')}</option>
          {projects.map((p) => (
            <option key={p.id} value={p.key}>
              {p.key} · {p.name}
            </option>
          ))}
        </select>
        <select aria-label={t('Durum')} value={q.status} onChange={(e) => setQ({ ...q, status: e.target.value })}>
          <option value="all">{t('Tüm kayıtlar (reddedilenler hariç)')}</option>
          <option value="approved">{t('Onaylı')}</option>
          <option value="submitted">{t('Onayda')}</option>
          <option value="draft">{t('Taslak')}</option>
        </select>
        <span className="tools">
          <ExportButton name={`${t('efor')}-${q.from}-${q.to}`} disabled={!data?.rows.length} sheets={() => (data ? exportSheets(data) : [])} />
          <PrintReport title={t('Efor raporu')} subtitle={`${dmy(q.from)} – ${dmy(q.to)} · ${project ? `${project.key} · ${project.name}` : t('Tüm projeler')}`} disabled={!data?.rows.length}>
            {body}
          </PrintReport>
        </span>
      </div>
      {error && <p className="error">{error}</p>}
      {body}
    </section>
  )
}

// EffortCharts: totals as tiles, then the first grouping as a chart:
// columns over time for week / month, horizontal bars otherwise. Each bar
// splits approved from not yet approved hours.
function EffortCharts({ data, label }: { data: EffortReport; label: (d: EffortDim, v: string) => string }) {
  const d0 = data.by[0]
  const groups = new Map<string, { label: string; hours: number; approved: number }>()
  for (const r of data.rows) {
    const k = r.keys[0]
    const g = groups.get(k) ?? { label: label(d0, r.labels[0]), hours: 0, approved: 0 }
    g.hours += r.hours
    g.approved += r.approved_hours
    groups.set(k, g)
  }
  const series = [
    { key: 'approved', label: t('Onaylı'), color: 'var(--series-1)' },
    { key: 'open', label: t('Onay bekleyen / taslak'), color: 'var(--series-4)' },
  ]
  const tiles = [
    { k: t('Toplam saat'), v: h(data.hours) },
    { k: t('Onaylı'), v: h(data.approved_hours), s: data.hours ? pct(Math.round((data.approved_hours / data.hours) * 100)) : undefined },
    { k: t('Faturalanır'), v: h(data.billable_hours), s: data.hours ? pct(Math.round((data.billable_hours / data.hours) * 100)) : undefined },
    { k: DIMS[d0], v: groups.size },
  ]
  const time = d0 === 'week' || d0 === 'month'
  const list = [...groups.entries()]
  return (
    <div className="viz">
      <Tiles items={tiles} />
      <div className="viz-card">
        <h3>{t('{dim} bazında saat', { dim: DIMS[d0] })}</h3>
        {time ? (
          <ColumnChart
            label={t('{dim} bazında saat', { dim: DIMS[d0] })}
            categories={list.map(([k]) => k)}
            catLabel={(c) => (d0 === 'week' ? dmy(c).slice(0, 5) : c)}
            series={series}
            values={[list.map(([, g]) => g.approved), list.map(([, g]) => Math.max(0, g.hours - g.approved))]}
            stacked
            format={h}
          />
        ) : (
          <BarList
            label={t('{dim} bazında saat', { dim: DIMS[d0] })}
            rows={list
              .sort((a, b) => b[1].hours - a[1].hours)
              .slice(0, 15)
              .map(([k, g]) => ({ key: k, label: g.label, values: [g.approved, Math.max(0, g.hours - g.approved)], note: h(g.hours) }))}
            series={series}
            stacked
            format={h}
          />
        )}
        {!time && groups.size > 15 && <p className="muted small">{t('En yüksek 15 satır gösteriliyor; tamamı aşağıdaki tabloda.')}</p>}
      </div>
    </div>
  )
}
