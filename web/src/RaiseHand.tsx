import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, type HelpRequest, type HelpUrgency } from './api'
import { t } from './i18n'
import { HelpCard } from './HelpCard'
import { URGENCY, helpError as message } from './helpText'

// RaiseHand: the panel's "raise your hand" button, the form, and the
// item's active requests.
export function RaiseHand({ itemId, canWrite }: { itemId: string; canWrite: boolean }) {
  const [items, setItems] = useState<HelpRequest[]>([])
  const [form, setForm] = useState<{ message: string; urgency: HelpUrgency } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [now] = useState(() => Date.now())
  const load = useCallback(() => {
    api<{ items: HelpRequest[] }>('GET', `/help-requests?item=${itemId}`)
      .then((r) => setItems(r.items))
      .catch(() => setItems([]))
  }, [itemId])
  useEffect(load, [load])

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!form) return
    setError(null)
    try {
      await api('POST', `/work-items/${itemId}/help-requests`, form)
      setForm(null)
      load()
      window.dispatchEvent(new Event('hpm:help'))
    } catch (err) {
      setError(message(err))
    }
  }
  const mineOpen = items.some((h) => h.mine)
  return (
    <div className="help-panel">
      {items.length > 0 && (
        <ul className="help-list compact">
          {items.map((h) => (
            <HelpCard
              key={h.id}
              h={h}
              now={now}
              onChanged={() => {
                load()
                window.dispatchEvent(new Event('hpm:help'))
              }}
            />
          ))}
        </ul>
      )}
      {canWrite && !mineOpen && !form && (
        <button className="help-raise" onClick={() => setForm({ message: '', urgency: 'normal' })}>
          ✋ {t('Elini kaldır')}
        </button>
      )}
      {form && (
        <form className="help-form" onSubmit={(e) => void submit(e)}>
          <label>
            {t('Nerede takıldınız? Ne tür destek lazım?')}
            <textarea rows={3} required autoFocus maxLength={2000} value={form.message} onChange={(e) => setForm({ ...form, message: e.target.value })} />
          </label>
          <div className="help-actions">
            <select aria-label={t('Aciliyet')} value={form.urgency} onChange={(e) => setForm({ ...form, urgency: e.target.value as HelpUrgency })}>
              {(['normal', 'high', 'blocker'] as const).map((u) => (
                <option key={u} value={u}>
                  {URGENCY[u]}
                </option>
              ))}
            </select>
            <button className="primary">{t('Yardım iste')}</button>
            <button type="button" className="link" onClick={() => setForm(null)}>
              {t('Vazgeç')}
            </button>
          </div>
          {error && <p className="error small">{error}</p>}
        </form>
      )}
    </div>
  )
}
