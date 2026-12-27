import { useCallback, useEffect, useState } from 'react'
import { api, ApiError, type ApprovalLevel, type ApprovalRule, type ApprovalRules as Rules, type ApprovalStep } from './api'
import { STEP } from './approvalText'
import { t } from './i18n'

// Approval rules (ADR 0055): which managers decide each step. Without a
// project this is the organization's default; with one, the project's own
// rules on top of it, with the people they mean today. Any one of the ticked
// approvers is enough. A change is saved at once.

const LEVELS: { id: ApprovalLevel; label: string }[] = [
  { id: 'pm', label: t('Proje yöneticisi') },
  { id: 'program', label: t('Program yöneticisi') },
  { id: 'portfolio', label: t('Portföy yöneticisi') },
  { id: 'pmo', label: t('Yetkili rol (PMO)') },
]

const HINT: Record<ApprovalStep, string> = {
  time: t('Gönderilen normal mesai saatleri'),
  overtime: t('Fazla mesai içeren zaman kayıtları'),
  budget_define: t('Yeni bütçe kalemi ya da kalemin kapsamı'),
  budget_increase: t('Kalem tutarının ya da saatinin artması'),
  budget_decrease: t('Kalem tutarının azalması ya da kalemin silinmesi'),
  billing: t('Hakedişin onaylanıp dönemin kilitlenmesi'),
  period: t('Projenin bir ayını zaman girişine kapatma'),
}

export default function ApprovalRules({ projectKey }: { projectKey?: string }) {
  const path = projectKey ? `/projects/${projectKey}/approval-rules` : '/approval-rules'
  const [rules, setRules] = useState<Rules | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api<Rules>('GET', path)
      .then(setRules)
      .catch((e: Error) => setError(e.message))
  }, [path])
  useEffect(load, [load])

  async function save(step: ApprovalStep, levels: ApprovalLevel[] | null) {
    setError(null)
    if (levels?.length === 0) return setError(t('Her adım için en az bir onaylayan seçin.'))
    setBusy(true)
    try {
      setRules(await api<Rules>('PUT', path, { rules: { [step]: levels } }))
    } catch (err) {
      setError(err instanceof ApiError && err.status === 403 ? t('Bu işlem için yetkiniz yok.') : err instanceof Error ? err.message : String(err))
      load()
    } finally {
      setBusy(false)
    }
  }

  if (!rules) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">{t('Yükleniyor…')}</p>

  const toggle = (r: ApprovalRule, l: ApprovalLevel) => save(r.step, r.levels.includes(l) ? r.levels.filter((x) => x !== l) : LEVELS.map((x) => x.id).filter((x) => x === l || r.levels.includes(x)))
  const lead: Partial<Record<ApprovalLevel, string>> = { program: rules.program_manager ?? t('atanmamış'), portfolio: rules.portfolio_manager ?? t('atanmamış') }

  return (
    <div className="approval-rules">
      {error && <p className="error" role="alert">{error}</p>}
      <div className="ts-scroll">
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Onay adımı')}</th>
              {LEVELS.map((l) => (
                <th key={l.id} className="ar-level">
                  {l.label}
                  {projectKey && lead[l.id] && <div className="muted small">{lead[l.id]}</div>}
                </th>
              ))}
              {projectKey && <th>{t('Şu an kim onaylar')}</th>}
              {projectKey && <th>{t('Kaynak kural')}</th>}
            </tr>
          </thead>
          <tbody>
            {rules.items.map((r) => (
              <tr key={r.step}>
                <td>
                  <strong>{STEP[r.step]}</strong>
                  <div className="muted small">{HINT[r.step]}</div>
                </td>
                {LEVELS.map((l) => (
                  <td key={l.id} className="ar-level">
                    <input type="checkbox" aria-label={`${STEP[r.step]}: ${l.label}`} checked={r.levels.includes(l.id)} disabled={!rules.can_edit || busy} onChange={() => void toggle(r, l.id)} />
                  </td>
                ))}
                {projectKey && (
                  <td>
                    {r.approvers.length > 0 ? r.approvers.join(', ') : '—'}
                    {r.fallback && <div className="small ar-warn">{t('Seçilen kademede kimse yok; yetkili roldekiler onaylar.')}</div>}
                  </td>
                )}
                {projectKey && (
                  <td>
                    {r.inherited ? (
                      <span className="muted">{t('Kurum varsayılanı')}</span>
                    ) : (
                      <>
                        {t('Projeye özel')}
                        {rules.can_edit && (
                          <>
                            {' '}
                            <button className="link" disabled={busy} onClick={() => void save(r.step, null)}>
                              {t('Varsayılana dön')}
                            </button>
                          </>
                        )}
                      </>
                    )}
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="muted small">
        {t('İşaretlenenlerden herhangi birinin onayı yeterlidir. Onay yetkisi olan roller (Roller ve yetkiler) her projede onaylayabilir; seçilen kademeye kimse atanmamışsa onay onlara gider.')}{' '}
        {!projectKey && t('Projeler bu varsayılanı kullanır; projenin Onaylar sekmesinde adım adım değiştirilebilir.')}
        {projectKey && rules.portfolio_locked && t('Bir adım program ya da portföy yöneticisine gittiği için projeyi başka portföye yalnızca portföy tanımlayanlar taşıyabilir.')}
      </p>
    </div>
  )
}
