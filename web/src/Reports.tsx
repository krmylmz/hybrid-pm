import { useEffect, useState } from 'react'
import { api, type EffortDim, type EffortReport, type Project } from './api'
import { t, locale } from './i18n'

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

export default function Reports() {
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

  return (
    <section className="page">
      <h2>{t('Efor raporu')}</h2>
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
        <a className="chip" href={`/api/v1/reports/effort?${qs}&format=xlsx`}>
          {t('Excel indir')}
        </a>
        <a className="chip" href={`/api/v1/reports/effort?${qs}&format=csv`}>
          {t('CSV indir')}
        </a>
      </div>
      {error && <p className="error">{error}</p>}
      {data && (
        <>
          <p className="muted small">
            {SCOPE[data.scope]}{' '}{t('· toplam {hours} saat ({approved_hours} onaylı, {billable_hours} faturalanır)', { hours: h(data.hours), approved_hours: h(data.approved_hours), billable_hours: h(data.billable_hours) })}
          </p>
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
      )}
    </section>
  )
}
