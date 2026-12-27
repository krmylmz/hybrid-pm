import { useEffect, useState } from 'react'
import { api, money, type DashboardItem, type ProgressHistory, type ProjectDashboard } from './api'
import { t, locale, pct, dmy } from './i18n'
import { ColumnChart } from './charts'
import { PrintReport } from './PrintDialog'

// Project dashboard (FR-801, ADR 0026): progress, milestones, budget vs
// actual, late and soon-due items, effort and the active sprint.

const HEALTH: Record<string, string> = { green: t('Yolunda'), amber: t('Risk var'), red: t('Sorunlu') }
const LEVEL: Record<string, string> = { none: t('Bütçe yok'), green: t('Bütçe içinde'), amber: t('Uyarı eşiği'), red: t('Alarm eşiği') }

function h(v: number): string {
  return v.toLocaleString(locale, { maximumFractionDigits: 1 })
}

function localToday(): string {
  const d = new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

function Bar({ value, label }: { value: number | null; label: string }) {
  const v = Math.max(0, Math.min(100, value ?? 0))
  return (
    <div className="dash-bar" role="img" aria-label={`${label}: ${pct(value ?? 0)}`}>
      <i style={{ width: `${v}%` }} />
    </div>
  )
}

function Items({ items, onOpen, empty, late }: { items: DashboardItem[]; onOpen: (key: string) => void; empty: string; late?: boolean }) {
  if (items.length === 0) return <p className="muted small">{empty}</p>
  return (
    <table className="grid">
      <tbody>
        {items.map((it) => (
          <tr key={it.key}>
            <td>
              <span className="muted">{it.key}</span>{' '}
              <button className="link" onClick={() => onOpen(it.key)}>
                {it.title}
              </button>
              {it.at_risk && (
                <span className="lvl amber small" style={{ marginLeft: 6 }} title={t('Planlanan bitiş son tarihten sonra')}>
                  {t('risk')}
                </span>
              )}
            </td>
            <td className="muted small">{it.assignee ?? ''}</td>
            <td className={late ? 'mw-overdue num' : 'num'} title={it.deadline ? t('Son tarih') : t('Planlanan bitiş')}>
              {dmy(it.due)}
              {late ? t(' · {days_late} gün', { days_late: it.days_late }) : ''}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

export default function Dashboard({ projectKey, title, onOpen }: { projectKey: string; title: string; onOpen: (key: string) => void }) {
  const [d, setD] = useState<ProjectDashboard | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [hist, setHist] = useState<ProgressHistory | null>(null)
  useEffect(() => {
    api<ProgressHistory>('GET', `/projects/${projectKey}/progress-history`)
      .then(setHist)
      .catch(() => setHist(null))
  }, [projectKey])
  useEffect(() => {
    api<ProjectDashboard>('GET', `/projects/${projectKey}/dashboard?today=${localToday()}`)
      .then(setD)
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  if (error) return <p className="error">{error}</p>
  if (!d) return <p className="muted">{t('Yükleniyor…')}</p>
  const p = d.progress
  const b = d.budget

  const body = (
    <section className="dash">
      <div className="dash-cards">
        <div className="dash-card">
          <h3>{t('İlerleme')}</h3>
          <p className="dash-big">{pct(p.done_pct ?? 0)}</p>
          <Bar value={p.done_pct} label={t('Biten iş oranı')} />
          <p className="small muted">
            {t('{done} / {items} iş bitti · {in_progress} devam ediyor · {todo} bekliyor', { done: p.done, items: p.items, in_progress: p.in_progress, todo: p.todo })}
          </p>
          {p.estimate_hours > 0 && <p className="small muted">{t('Biten işlerin tahmini saatteki payı: {pct}', { pct: pct(p.done_hours_pct ?? 0) })}</p>}
        </div>
        <div className="dash-card">
          <h3>{t('Efor')}</h3>
          <p className="dash-big">{h(p.logged_hours)}{' '}{t('sa')}</p>
          <p className="small muted">
            {t('girildi ({approved_hours} sa onaylı) · tahmin {estimate_hours} sa · kalan {remaining_hours} sa', { approved_hours: h(p.approved_hours), estimate_hours: h(p.estimate_hours), remaining_hours: h(p.remaining_hours) })}
          </p>
          {p.story_points > 0 && (
            <p className="small muted">
              {t('Story point: {done_points} / {story_points}', { done_points: h(p.done_points), story_points: h(p.story_points) })}
            </p>
          )}
        </div>
        <div className="dash-card">
          <h3>{t('Bütçe')}</h3>
          {b ? (
            <>
              <p className="dash-big">{money(b.actual_cost, d.currency)}</p>
              <Bar value={b.actual_pct} label={t('Bütçe tüketimi')} />
              <p className="small muted">
                {t('Bütçe {budget} · plan {planned_cost} · kalan {remaining}', { budget: money(b.budget, d.currency), planned_cost: money(b.planned_cost, d.currency), remaining: money(b.remaining, d.currency) })}
              </p>
              <span className={`lvl ${b.level}`}>{LEVEL[b.level] ?? b.level}</span>
            </>
          ) : (
            <p className="muted small">{t('Bütçe ya da maliyet kaydı yok.')}</p>
          )}
        </div>
        <div className="dash-card">
          <h3>{t('Durum')}</h3>
          <p className="dash-big">
            {d.late_count > 0 ? <span className="mw-overdue">{d.late_count}{' '}{t('geciken iş')}</span> : t('Geciken iş yok')}
          </p>
          <p className="small muted">
            {t('{n} iş son tarihi aşacak şekilde planlı · sağlık:', { n: d.at_risk_count })}{' '}{d.project.health ? <span className={`lvl ${d.project.health}`}>{HEALTH[d.project.health]}</span> : t('girilmedi')}
          </p>
          {d.sprint && (
            <p className="small">
              <strong>{d.sprint.name}</strong>{t(': {done_points} / {scope_points} SP bitti · {days_left} gün kaldı', { done_points: h(d.sprint.done_points), scope_points: h(d.sprint.scope_points), days_left: d.sprint.days_left })}
            </p>
          )}
        </div>
      </div>
      {hist && hist.points.length > 1 && (
        <div className="viz viz-card" style={{ marginBottom: 16 }}>
          <h3>{t('Tamamlanma geçmişi')}</h3>
          <p className="muted small" style={{ margin: '0 0 6px' }}>
            {hist.weighting === 'hours' ? t('Yaprak işlerin tamamlanma yüzdesi, tahmini saate göre ağırlıklı; haftalık.') : t('Yaprak işlerin ortalama tamamlanma yüzdesi; haftalık.')}
          </p>
          <ColumnChart
            label={t('Tamamlanma geçmişi')}
            categories={hist.points.map((x) => x.date)}
            catLabel={(c) => dmy(c).slice(0, 5)}
            series={[{ key: 'pct', label: t('Tamamlanma'), color: 'var(--series-3)' }]}
            values={[hist.points.map((x) => x.percent)]}
            format={(v) => pct(Math.round(v))}
            height={180}
          />
        </div>
      )}
      <div className="dash-grid">
        <div>
          <h3>{t('Milestone\'lar')}</h3>
          {d.milestones.length === 0 ? (
            <p className="muted small">{t('Milestone yok.')}</p>
          ) : (
            <table className="grid">
              <tbody>
                {d.milestones.map((m) => (
                  <tr key={m.key}>
                    <td>
                      <span className="muted">{m.key}</span>{' '}
                      <button className="link" onClick={() => onOpen(m.key)}>
                        {m.title}
                      </button>
                    </td>
                    <td className="num">{dmy(m.due)}</td>
                    <td>{m.done ? <span className="lvl green">{t('Tamam')}</span> : m.days_late > 0 ? <span className="lvl red">{t('{n} gün gecikti', { n: m.days_late })}</span> : m.at_risk ? <span className="lvl amber">{t('Risk')}</span> : <span className="lvl">{t('Planda')}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
        <div>
          <h3>{t('Geciken işler')}{' '}{d.late_count > d.late.length && <span className="muted small">{t('(ilk {length})', { length: d.late.length })}</span>}</h3>
          <Items items={d.late} onOpen={onOpen} empty={t('Geciken iş yok.')} late />
          <h3>{t('Önümüzdeki 14 gün')}</h3>
          <Items items={d.due_soon} onOpen={onOpen} empty={t('Yaklaşan bitiş yok.')} />
        </div>
      </div>
    </section>
  )
  return (
    <>
      <div className="tab-tools">
        <PrintReport title={t('{title}: proje özeti', { title })}>{body}</PrintReport>
      </div>
      {body}
    </>
  )
}
