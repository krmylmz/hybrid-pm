import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, money, type BudgetChange, type BudgetLine } from './api'
import { explainBudget, STEP } from './approvalText'
import { TRAVEL_KIND } from './travelText'
import { t, dmy, num } from './i18n'

// Budget changes waiting for approval (ADR 0055): a project's (with the
// decided ones), or everything the caller may decide (İşlerim > Onaylar).

const STATUS: Record<BudgetChange['status'], string> = { pending: t('Onay bekliyor'), approved: t('Onaylandı'), rejected: t('Reddedildi'), withdrawn: t('Geri çekildi') }
const LEVEL: Record<BudgetChange['status'], string> = { pending: 'amber', approved: 'green', rejected: 'red', withdrawn: '' }

function kind(l: BudgetLine): string {
  return l.travel_kind ? `${t('Seyahat')} · ${TRAVEL_KIND[l.travel_kind]}` : l.category === 'labor' ? t('İşçilik') : t('İşçilik dışı')
}

function Amount({ l }: { l: BudgetLine }) {
  return (
    <>
      {money(l.amount, l.currency)}
      {l.hours !== null && <span className="muted"> · {t('{h} saat', { h: num(l.hours) })}</span>}
    </>
  )
}

export default function BudgetChanges({ projectKey, onlyPending, onChanged }: { projectKey?: string; onlyPending?: boolean; onChanged?: () => void }) {
  const [items, setItems] = useState<BudgetChange[] | null>(null)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [reject, setReject] = useState<{ id: string; note: string } | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api<{ items: BudgetChange[] }>('GET', projectKey ? `/projects/${projectKey}/budget-changes` : '/budget-changes')
      .then((r) => setItems(r.items))
      .catch((e: unknown) => setMsg({ ok: false, text: explainBudget(e) }))
  }, [projectKey])
  useEffect(load, [load])

  async function run(fn: () => Promise<unknown>, ok: string) {
    setMsg(null)
    setBusy(true)
    try {
      await fn()
      setMsg({ ok: true, text: ok })
      setReject(null)
      onChanged?.()
    } catch (err) {
      setMsg({ ok: false, text: explainBudget(err) })
    } finally {
      setBusy(false)
      load()
    }
  }

  if (!items) return msg ? <p className="error" role="alert">{msg.text}</p> : <p className="muted">{t('Yükleniyor…')}</p>
  const shown = onlyPending ? items.filter((c) => c.status === 'pending') : items

  return (
    <div>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {shown.length === 0 ? (
        <p className="muted">{projectKey ? t('Onaya gönderilmiş bütçe değişikliği yok.') : t('Onayınızı bekleyen bütçe değişikliği yok.')}</p>
      ) : (
        <div className="ts-scroll">
          <table className="grid">
            <thead>
              <tr>
                {!projectKey && <th>{t('Proje')}</th>}
                <th>{t('Değişiklik')}</th>
                <th>{t('Kalem')}</th>
                <th className="num">{t('Önce')}</th>
                <th className="num">{t('Sonra')}</th>
                <th>{t('İsteyen')}</th>
                {projectKey && <th>{t('Durum')}</th>}
                <th />
              </tr>
            </thead>
            <tbody>
              {shown.map((c) => {
                const l = (c.after ?? c.before)!
                return (
                  <tr key={c.id}>
                    {!projectKey && (
                      <td title={c.project_name}>
                        <strong>{c.project_key}</strong> <span className="muted small">{c.project_name}</span>
                      </td>
                    )}
                    <td>{STEP[c.step]}</td>
                    <td>
                      {l.label}
                      <div className="muted small">
                        {kind(l)}
                        {l.work_item_key && ` · ${l.work_item_key} ${l.work_item_title ?? ''}`}
                      </div>
                    </td>
                    <td className="num">{c.before ? <Amount l={c.before} /> : '—'}</td>
                    <td className="num">{c.after ? <Amount l={c.after} /> : t('silinecek')}</td>
                    <td>
                      {c.requested_by ?? '—'}
                      <div className="muted small">{dmy(c.requested_at.slice(0, 10))}</div>
                    </td>
                    {projectKey && (
                      <td>
                        <span className={`lvl ${LEVEL[c.status]}`}>{STATUS[c.status]}</span>
                        <div className="muted small">
                          {c.status === 'pending' ? t('Bekleyen: {names}', { names: c.approvers.join(', ') || '—' }) : `${c.decided_by ?? ''} ${dmy(c.decided_at?.slice(0, 10) ?? null)}`}
                          {c.decision_note && `: ${c.decision_note}`}
                        </div>
                      </td>
                    )}
                    <td className="actions-cell">
                      {c.can_decide && reject?.id !== c.id && (
                        <>
                          <button className="chip" disabled={busy} onClick={() => void run(() => api('POST', `/budget-changes/${c.id}/decide`, { action: 'approve' }), t('Bütçe değişikliği onaylandı ve uygulandı.'))}>
                            {t('Onayla')}
                          </button>{' '}
                          <button className="chip" disabled={busy} onClick={() => setReject({ id: c.id, note: '' })}>
                            {t('Reddet')}
                          </button>
                        </>
                      )}
                      {reject?.id === c.id && (
                        <form
                          className="inline-form"
                          onSubmit={(e: FormEvent) => {
                            e.preventDefault()
                            void run(() => api('POST', `/budget-changes/${c.id}/decide`, { action: 'reject', note: reject.note }), t('Bütçe değişikliği reddedildi.'))
                          }}
                        >
                          <input aria-label={t('Ret gerekçesi')} placeholder={t('Ret gerekçesi')} value={reject.note} onChange={(e) => setReject({ id: c.id, note: e.target.value })} required maxLength={2000} autoFocus />
                          <button className="chip" disabled={busy}>{t('Reddet')}</button>
                          <button type="button" className="link" onClick={() => setReject(null)}>
                            {t('Vazgeç')}
                          </button>
                        </form>
                      )}
                      {c.can_withdraw && reject?.id !== c.id && (
                        <button className="link" disabled={busy} onClick={() => void run(() => api('POST', `/budget-changes/${c.id}/withdraw`), t('Bütçe değişikliği geri çekildi.'))}>
                          {t('Geri çek')}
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
    </div>
  )
}
