import { useCallback, useEffect, useState } from 'react'
import { api, money, type BillingDue } from './api'
import Billing from './Billing'
import BudgetChanges from './BudgetChanges'
import { Approvals as TimeApprovals } from './Timesheet'
import { t, dmy, num, pct } from './i18n'

// Everything waiting for the caller's decision (İşlerim > Onaylar, ADR
// 0055): time and overtime, budget changes, and due billings, from every
// project whose approval rules name them.
export default function Approvals({ onDecided }: { onDecided: () => void }) {
  return (
    <div className="inbox">
      <TimeApprovals onDecided={onDecided} />
      <section className="panel">
        <h3>{t('Onay bekleyen bütçe değişiklikleri')}</h3>
        <BudgetChanges onChanged={onDecided} />
      </section>
      <Billings onDecided={onDecided} />
    </div>
  )
}

function Billings({ onDecided }: { onDecided: () => void }) {
  const [items, setItems] = useState<BillingDue[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [open, setOpen] = useState<string | null>(null) // project key

  const load = useCallback(() => {
    api<{ items: BillingDue[] }>('GET', '/billing-approvals')
      .then((r) => setItems(r.items))
      .catch((e: Error) => setError(e.message))
  }, [])
  useEffect(load, [load])

  return (
    <section className="panel">
      <h3>{t('Onay bekleyen hakedişler')}</h3>
      {error && <p className="error" role="alert">{error}</p>}
      {items === null ? (
        !error && <p className="muted">{t('Yükleniyor…')}</p>
      ) : items.length === 0 ? (
        <p className="muted">{t('Tarihi gelmiş ve onayınızı bekleyen hakediş yok.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Proje')}</th>
              <th>{t('Hakediş')}</th>
              <th>{t('Tarih')}</th>
              <th className="num">{t('Oran')}</th>
              <th className="num">{t('Tutar')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {items.map((b) => (
              <tr key={b.id}>
                <td>
                  <strong>{b.project_key}</strong> <span className="muted small">{b.project_name}</span>
                </td>
                <td>{b.name}</td>
                <td>{dmy(b.due_date)}</td>
                <td className="num">{pct(num(b.percent))}</td>
                <td className="num">{money(b.amount, b.currency)}</td>
                <td className="actions-cell">
                  <button className="chip" aria-expanded={open === b.project_key} onClick={() => setOpen(open === b.project_key ? null : b.project_key)}>
                    {open === b.project_key ? t('Kapat') : t('İncele ve onayla')}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {open && (
        <Billing
          key={open}
          projectKey={open}
          onApproved={() => {
            load()
            onDecided()
          }}
        />
      )}
    </section>
  )
}
