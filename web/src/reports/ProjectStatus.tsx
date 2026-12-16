import { useEffect, useState } from 'react'
import { api, type Portfolio, type ProjectStatusReport } from '../api'
import { num, t, pct, dmy } from '../i18n'
import { BarList, Donut, Tiles } from '../charts'

// Project status (FR-802, ADR 0038): every project the caller can see, from
// the same figures as each project's "Özet" tab. Budgets are compared as
// percentages because projects can use different currencies.

const HEALTH: Record<string, string> = { green: t('Yolunda'), amber: t('Risk var'), red: t('Sorunlu') }

function localToday(): string {
  const d = new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

export default function ProjectStatus() {
  const [portfolios, setPortfolios] = useState<Portfolio[]>([])
  const [portfolio, setPortfolio] = useState('')
  const [data, setData] = useState<ProjectStatusReport | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: Portfolio[] }>('GET', '/portfolios')
      .then((r) => setPortfolios(r.items))
      .catch(() => setPortfolios([]))
  }, [])
  useEffect(() => {
    const q = new URLSearchParams({ today: localToday() })
    if (portfolio) q.set('portfolio', portfolio)
    api<ProjectStatusReport>('GET', `/reports/projects?${q}`)
      .then((r) => {
        setData(r)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }, [portfolio])

  const ps = data?.projects ?? []
  const items = ps.reduce((a, p) => a + p.progress.items, 0)
  const done = ps.reduce((a, p) => a + p.progress.done, 0)
  const late = ps.reduce((a, p) => a + p.late_count, 0)
  const help = ps.reduce((a, p) => a + p.open_help_requests, 0)
  const overBudget = ps.filter((p) => p.budget && (p.budget.level === 'red' || p.budget.level === 'amber')).length
  const health = { green: 0, amber: 0, red: 0, none: 0 }
  for (const p of ps) health[p.project.health ?? 'none']++

  return (
    <section>
      <div className="inline-form">
        <select aria-label={t('Portföy')} value={portfolio} onChange={(e) => setPortfolio(e.target.value)}>
          <option value="">{t('Tüm projeler')}</option>
          {portfolios.map((f) => (
            <option key={f.id} value={f.id}>
              {f.name}
            </option>
          ))}
        </select>
      </div>
      {error && <p className="error">{error}</p>}
      {data && ps.length === 0 && <p className="muted">{t('Görebildiğiniz proje yok.')}</p>}
      {data && ps.length > 0 && (
        <div className="viz">
          <Tiles
            items={[
              { k: t('Proje'), v: ps.length },
              { k: t('Tamamlanan iş'), v: pct(items ? Math.round((done / items) * 100) : 0), s: t('{done} / {items} iş', { done, items }) },
              { k: t('Geciken iş'), v: late, tone: late > 0 ? 'red' : undefined },
              { k: t('Bütçe eşiğini aşan proje'), v: overBudget, tone: overBudget > 0 ? 'amber' : undefined },
              { k: t('Açık yardım talebi'), v: help, tone: help > 0 ? 'amber' : undefined },
            ]}
          />
          <div className="viz-grid">
            <div className="viz-card">
              <h3>{t('Tamamlanma')}</h3>
              <BarList
                label={t('Projelerin tamamlanma yüzdesi')}
                series={[
                  { key: 'count', label: t('İş sayısına göre'), color: 'var(--series-1)' },
                  { key: 'hours', label: t('Tahmini saate göre'), color: 'var(--series-3)' },
                ]}
                max={100}
                format={(v) => pct(Math.round(v))}
                rows={ps.map((p) => ({ key: p.project.key, label: `${p.project.key} · ${p.project.name}`, values: [p.progress.done_pct, p.progress.done_hours_pct] }))}
              />
            </div>
            <div className="viz-card">
              <h3>{t('Bütçe tüketimi')}</h3>
              <BarList
                label={t('Bütçeye göre planlanan ve gerçekleşen maliyet yüzdesi')}
                series={[
                  { key: 'planned', label: t('Planlanan / bütçe'), color: 'var(--series-1)' },
                  { key: 'actual', label: t('Gerçekleşen / bütçe'), color: 'var(--series-2)' },
                ]}
                max={Math.max(100, ...ps.flatMap((p) => [p.budget?.planned_pct ?? 0, p.budget?.actual_pct ?? 0]))}
                mark={{ value: 100, label: t('Bütçe') }}
                format={(v) => pct(Math.round(v))}
                rows={ps
                  .filter((p) => p.budget && p.budget.budget > 0)
                  .map((p) => ({ key: p.project.key, label: p.project.key, values: [p.budget!.planned_pct, p.budget!.actual_pct] }))}
              />
              {ps.every((p) => !p.budget || p.budget.budget === 0) && <p className="muted small">{t('Bütçesi girilmiş proje yok.')}</p>}
            </div>
            <div className="viz-card">
              <h3>{t('Geciken ve riskli işler')}</h3>
              <BarList
                label={t('Proje başına geciken ve riskli iş')}
                series={[
                  { key: 'late', label: t('Geciken'), color: 'var(--series-2)' },
                  { key: 'risk', label: t('Son tarih riski'), color: 'var(--series-4)' },
                ]}
                stacked
                format={(v) => num(v, 0)}
                rows={ps.filter((p) => p.late_count + p.at_risk_count > 0).map((p) => ({ key: p.project.key, label: p.project.key, values: [p.late_count, p.at_risk_count] }))}
              />
              {ps.every((p) => p.late_count + p.at_risk_count === 0) && <p className="muted small">{t('Geciken veya riskli iş yok.')}</p>}
            </div>
            <div className="viz-card">
              <h3>{t('Proje sağlığı')}</h3>
              <Donut
                label={t('Projelerin sağlık durumu')}
                format={(v) => num(v, 0)}
                parts={[
                  { key: 'green', label: HEALTH.green, value: health.green, color: 'var(--status-good)' },
                  { key: 'amber', label: HEALTH.amber, value: health.amber, color: 'var(--status-warn)' },
                  { key: 'red', label: HEALTH.red, value: health.red, color: 'var(--status-bad)' },
                  { key: 'none', label: t('Belirtilmemiş'), value: health.none, color: 'var(--border)' },
                ]}
              />
            </div>
          </div>
          <table className="grid" style={{ marginTop: 16 }}>
            <thead>
              <tr>
                <th>{t('Proje')}</th>
                <th>{t('Sağlık')}</th>
                <th className="num">{t('İş')}</th>
                <th className="num">{t('Tamamlanma')}</th>
                <th className="num">{t('Geciken')}</th>
                <th className="num">{t('Bütçe')}</th>
                <th className="num">{t('Gerçekleşen')}</th>
                <th>{t('Sıradaki kilometre taşı')}</th>
                <th className="num">{t('Yardım')}</th>
              </tr>
            </thead>
            <tbody>
              {ps.map((p) => (
                <tr key={p.project.key}>
                  <td>
                    <b>{p.project.key}</b> {p.project.name}
                  </td>
                  <td>{p.project.health ? <span className={`lvl ${p.project.health}`}>{HEALTH[p.project.health]}</span> : <span className="muted">—</span>}</td>
                  <td className="num">{p.progress.items}</td>
                  <td className="num">{p.progress.done_pct === null ? '—' : pct(Math.round(p.progress.done_pct))}</td>
                  <td className="num">{p.late_count || '—'}</td>
                  <td className="num">{p.budget?.budget ? `${num(p.budget.budget, 0)} ${p.currency}` : '—'}</td>
                  <td className="num">
                    {p.budget ? (
                      <span className={p.budget.level && p.budget.level !== 'none' ? `lvl ${p.budget.level}` : ''}>{p.budget.actual_pct === null ? num(p.budget.actual_cost, 0) : pct(Math.round(p.budget.actual_pct))}</span>
                    ) : (
                      '—'
                    )}
                  </td>
                  <td>{p.next_milestone ? `${dmy(p.next_milestone.due)} · ${p.next_milestone.title}` : <span className="muted">—</span>}</td>
                  <td className="num">{p.open_help_requests || '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {data.truncated && <p className="muted small">{t('İlk 100 proje gösteriliyor.')}</p>}
        </div>
      )}
    </section>
  )
}
