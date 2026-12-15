import { useEffect, useState } from 'react'
import { api, money, type DashboardItem, type ProjectDashboard } from './api'

// Project dashboard (FR-801, ADR 0026): progress, milestones, budget vs
// actual, late and soon-due items, effort and the active sprint.

const HEALTH: Record<string, string> = { green: 'Yolunda', amber: 'Risk var', red: 'Sorunlu' }
const LEVEL: Record<string, string> = { none: 'Bütçe yok', green: 'Bütçe içinde', amber: 'Uyarı eşiği', red: 'Alarm eşiği' }

function h(v: number): string {
  return v.toLocaleString('tr-TR', { maximumFractionDigits: 1 })
}

function dmy(iso: string | null): string {
  return iso ? `${iso.slice(8)}.${iso.slice(5, 7)}.${iso.slice(0, 4)}` : '—'
}

function localToday(): string {
  const d = new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

function Bar({ value, label }: { value: number | null; label: string }) {
  const v = Math.max(0, Math.min(100, value ?? 0))
  return (
    <div className="dash-bar" role="img" aria-label={`${label}: %${value ?? 0}`}>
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
                <span className="lvl amber small" style={{ marginLeft: 6 }} title="Planlanan bitiş son tarihten sonra">
                  risk
                </span>
              )}
            </td>
            <td className="muted small">{it.assignee ?? ''}</td>
            <td className={late ? 'mw-overdue num' : 'num'} title={it.deadline ? 'Son tarih' : 'Planlanan bitiş'}>
              {dmy(it.due)}
              {late ? ` · ${it.days_late} gün` : ''}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

export default function Dashboard({ projectKey, onOpen }: { projectKey: string; onOpen: (key: string) => void }) {
  const [d, setD] = useState<ProjectDashboard | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    api<ProjectDashboard>('GET', `/projects/${projectKey}/dashboard?today=${localToday()}`)
      .then(setD)
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  if (error) return <p className="error">{error}</p>
  if (!d) return <p className="muted">Yükleniyor…</p>
  const p = d.progress
  const b = d.budget

  return (
    <section className="dash">
      <div className="dash-cards">
        <div className="dash-card">
          <h3>İlerleme</h3>
          <p className="dash-big">%{p.done_pct ?? 0}</p>
          <Bar value={p.done_pct} label="Biten iş oranı" />
          <p className="small muted">
            {p.done} / {p.items} iş bitti · {p.in_progress} devam ediyor · {p.todo} bekliyor
          </p>
          {p.estimate_hours > 0 && <p className="small muted">Tahmini saatin %{p.done_hours_pct ?? 0}'i biten işlerde</p>}
        </div>
        <div className="dash-card">
          <h3>Efor</h3>
          <p className="dash-big">{h(p.logged_hours)} sa</p>
          <p className="small muted">
            girildi ({h(p.approved_hours)} sa onaylı) · tahmin {h(p.estimate_hours)} sa · kalan {h(p.remaining_hours)} sa
          </p>
          {p.story_points > 0 && (
            <p className="small muted">
              Story point: {h(p.done_points)} / {h(p.story_points)}
            </p>
          )}
        </div>
        <div className="dash-card">
          <h3>Bütçe</h3>
          {b ? (
            <>
              <p className="dash-big">{money(b.actual_cost, d.currency)}</p>
              <Bar value={b.actual_pct} label="Bütçe tüketimi" />
              <p className="small muted">
                Bütçe {money(b.budget, d.currency)} · plan {money(b.planned_cost, d.currency)} · kalan {money(b.remaining, d.currency)}
              </p>
              <span className={`lvl ${b.level}`}>{LEVEL[b.level] ?? b.level}</span>
            </>
          ) : (
            <p className="muted small">Bütçe ya da maliyet kaydı yok.</p>
          )}
        </div>
        <div className="dash-card">
          <h3>Durum</h3>
          <p className="dash-big">
            {d.late_count > 0 ? <span className="mw-overdue">{d.late_count} geciken iş</span> : 'Geciken iş yok'}
          </p>
          <p className="small muted">
            {d.at_risk_count} iş son tarihi aşacak şekilde planlı · sağlık: {d.project.health ? <span className={`lvl ${d.project.health}`}>{HEALTH[d.project.health]}</span> : 'girilmedi'}
          </p>
          {d.sprint && (
            <p className="small">
              <strong>{d.sprint.name}</strong>: {h(d.sprint.done_points)} / {h(d.sprint.scope_points)} SP bitti · {d.sprint.days_left} gün kaldı
            </p>
          )}
        </div>
      </div>
      <div className="dash-grid">
        <div>
          <h3>Milestone'lar</h3>
          {d.milestones.length === 0 ? (
            <p className="muted small">Milestone yok.</p>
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
                    <td>{m.done ? <span className="lvl green">Tamam</span> : m.days_late > 0 ? <span className="lvl red">{m.days_late} gün gecikti</span> : m.at_risk ? <span className="lvl amber">Risk</span> : <span className="lvl">Planda</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
        <div>
          <h3>Geciken işler {d.late_count > d.late.length && <span className="muted small">(ilk {d.late.length})</span>}</h3>
          <Items items={d.late} onOpen={onOpen} empty="Geciken iş yok." late />
          <h3>Önümüzdeki 14 gün</h3>
          <Items items={d.due_soon} onOpen={onOpen} empty="Yaklaşan bitiş yok." />
        </div>
      </div>
    </section>
  )
}
