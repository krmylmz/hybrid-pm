import { useEffect, useState } from 'react'
import { api, NOTIFICATION_LABEL, type NotificationPref } from './api'
import { t } from './i18n'

// Per-user notification channels (FR-902): in app and e-mail per kind.
export default function NotificationPrefs() {
  const [prefs, setPrefs] = useState<NotificationPref[]>([])
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: NotificationPref[] }>('GET', '/notification-prefs')
      .then((r) => setPrefs(r.items))
      .catch((e: Error) => setError(e.message))
  }, [])

  async function save(p: NotificationPref) {
    setError(null)
    try {
      const r = await api<{ items: NotificationPref[] }>('PUT', '/notification-prefs', { items: [p] })
      setPrefs(r.items)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  return (
    <div className="card">
      <h2>{t('Bildirim tercihleri')}</h2>
      <p className="muted">{t('Hangi olaylardan uygulama içinde ve e-postayla haberdar olacağınızı seçin.')}</p>
      {error && <p className="error" role="alert">{error}</p>}
      <table className="grid prefs">
        <thead>
          <tr>
            <th>{t('Olay')}</th>
            <th>{t('Uygulama')}</th>
            <th>{t('E-posta')}</th>
          </tr>
        </thead>
        <tbody>
          {prefs.map((p) => (
            <tr key={p.kind}>
              <td>{NOTIFICATION_LABEL[p.kind] ?? p.kind}</td>
              <td>
                <input type="checkbox" aria-label={t('{v}: uygulama içi', { v: NOTIFICATION_LABEL[p.kind] })} checked={p.in_app} onChange={(e) => void save({ ...p, in_app: e.target.checked })} />
              </td>
              <td>
                <input type="checkbox" aria-label={t('{v}: e-posta', { v: NOTIFICATION_LABEL[p.kind] })} checked={p.email} onChange={(e) => void save({ ...p, email: e.target.checked })} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
