import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, can, type Me, type ProjectPeriod, type ProjectPeriods } from './api'
import ApprovalRules from './ApprovalRules'
import BudgetChanges from './BudgetChanges'
import PeriodState from './PeriodState'
import { t, monthName, num } from './i18n'

// Project tab "Onaylar" (ADR 0055): budget changes sent for approval, the
// project's own month close, and who approves each step in this project.
export default function ProjectApprovals({ projectKey, me }: { projectKey: string; me: Me }) {
  return (
    <>
      {can(me, 'tab.budget') && (
        <section className="viz-section">
          <h3>{t('Bütçe değişiklikleri')}</h3>
          <BudgetChanges projectKey={projectKey} />
        </section>
      )}
      <Months projectKey={projectKey} />
      <section className="viz-section">
        <h3>{t('Onay kuralları')}</h3>
        <ApprovalRules projectKey={projectKey} />
      </section>
    </>
  )
}

function explain(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'period_closed') return t('Bu ay zaten kapalı.')
    if (err.code === 'period_open') return t('Bu ay kapalı değil.')
    if (err.status === 403) return t('Bu işlem için yetkiniz yok.')
  }
  return err instanceof Error ? err.message : String(err)
}

function Months({ projectKey }: { projectKey: string }) {
  const [year, setYear] = useState(() => new Date().getFullYear())
  const [data, setData] = useState<ProjectPeriods | null>(null)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [force, setForce] = useState<ProjectPeriod | null>(null)
  const [reopen, setReopen] = useState<{ month: string; reason: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const base = `/projects/${projectKey}/time-periods`

  const load = useCallback(() => {
    api<ProjectPeriods>('GET', `${base}?year=${year}`)
      .then(setData)
      .catch((e: unknown) => setMsg({ ok: false, text: explain(e) }))
  }, [base, year])
  useEffect(load, [load])

  async function close(p: ProjectPeriod, forced: boolean) {
    setMsg(null)
    setBusy(true)
    try {
      await api('POST', `${base}/${p.month}/close`, { force: forced })
      setForce(null)
      setMsg({ ok: true, text: t('{month} bu proje için kapatıldı.', { month: `${monthName(p.month)} ${year}` }) })
      load()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'period_has_open_time') setForce(p)
      else setMsg({ ok: false, text: explain(err) })
    } finally {
      setBusy(false)
    }
  }

  async function doReopen(e: FormEvent) {
    e.preventDefault()
    if (!reopen) return
    setMsg(null)
    setBusy(true)
    try {
      await api('POST', `${base}/${reopen.month}/reopen`, { reason: reopen.reason })
      setMsg({ ok: true, text: t('{month} bu proje için yeniden açıldı.', { month: `${monthName(reopen.month)} ${year}` }) })
      setReopen(null)
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    } finally {
      setBusy(false)
    }
  }

  // Months with something to show: time in them, or a close.
  const months = (data?.months ?? []).filter((p) => p.draft + p.submitted + p.approved + p.rejected > 0 || p.closed || p.reopened_at)
  return (
    <section className="viz-section">
      <div className="tp-head">
        <h3>{t('Dönem kapanışı')}</h3>
        <div className="tp-year">
          <button className="chip" aria-label={t('Önceki yıl')} onClick={() => setYear(year - 1)}>
            ‹
          </button>
          <strong>{year}</strong>
          <button className="chip" aria-label={t('Sonraki yıl')} onClick={() => setYear(year + 1)}>
            ›
          </button>
        </div>
      </div>
      <p className="muted small">{t('Biten bir ay yalnızca bu proje için kapatılabilir: projeye o ay için zaman girilemez, değiştirilemez, onaylanamaz. Kurum genelindeki kapanış (Ayarlar > Zaman politikası) bütün projeleri kapsar.')}</p>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {force && (
        <div className="tp-confirm" role="alertdialog" aria-label={t('Kapanışı onayla')}>
          <p>
            {t('{month} ayında henüz onaylanmamış {n} kayıt var (taslak, onayda ya da reddedilmiş). Kapatırsanız olduğu gibi kilitlenir ve gerçekleşen maliyete girmez.', { month: `${monthName(force.month)} ${year}`, n: force.draft + force.submitted + force.rejected })}
          </p>
          <div className="row-actions">
            <button className="primary" disabled={busy} onClick={() => void close(force, true)}>
              {t('Yine de kapat')}
            </button>
            <button className="chip" onClick={() => setForce(null)}>
              {t('Vazgeç')}
            </button>
          </div>
        </div>
      )}
      {reopen && (
        <form className="tp-confirm" onSubmit={doReopen}>
          <label>
            {t('{month} neden yeniden açılıyor?', { month: `${monthName(reopen.month)} ${year}` })}
            <input value={reopen.reason} onChange={(e) => setReopen({ ...reopen, reason: e.target.value })} required maxLength={2000} autoFocus />
          </label>
          <div className="row-actions">
            <button className="primary" disabled={busy || reopen.reason.trim() === ''}>
              {t('Yeniden aç')}
            </button>
            <button type="button" className="chip" onClick={() => setReopen(null)}>
              {t('Vazgeç')}
            </button>
          </div>
        </form>
      )}
      {data === null ? (
        !msg && <p className="muted">{t('Yükleniyor…')}</p>
      ) : months.length === 0 ? (
        <p className="muted">{t('Bu yıl projeye zaman girilmedi.')}</p>
      ) : (
        <div className="ts-scroll">
          <table className="grid tp-grid">
            <thead>
              <tr>
                <th>{t('Ay')}</th>
                <th>{t('Durum')}</th>
                <th className="num">{t('Taslak')}</th>
                <th className="num">{t('Onayda')}</th>
                <th className="num">{t('Reddedildi')}</th>
                <th className="num">{t('Onaylandı')}</th>
                <th className="num">{t('Saat')}</th>
                <th className="num">{t('Fazla mesai')}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {months.map((p) => {
                const warn = (n: number) => (p.ended && !p.closed && !p.org_closed && n > 0 ? 'num tp-warn' : 'num')
                return (
                  <tr key={p.month}>
                    <td>{monthName(p.month)}</td>
                    <td>
                      {!p.closed && p.org_closed ? <span className="tp-state tp-closed">🔒 {t('Kurum genelinde kapalı')}</span> : <PeriodState p={p} />}
                    </td>
                    <td className={warn(p.draft)}>{p.draft || ''}</td>
                    <td className={warn(p.submitted)}>{p.submitted || ''}</td>
                    <td className={warn(p.rejected)}>{p.rejected || ''}</td>
                    <td className="num">{p.approved || ''}</td>
                    <td className="num">{p.hours ? num(p.hours) : ''}</td>
                    <td className="num">{p.overtime ? num(p.overtime) : ''}</td>
                    <td className="tp-action">
                      {p.ended && !p.closed && !p.org_closed && data.can_close && (
                        <button className="chip" disabled={busy} onClick={() => void close(p, false)}>
                          🔒 {t('Kapat')}
                        </button>
                      )}
                      {p.closed && data.can_reopen && (
                        <button className="chip" disabled={busy} onClick={() => setReopen({ month: p.month, reason: '' })}>
                          {t('Yeniden aç')}
                        </button>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
