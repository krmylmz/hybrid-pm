import { useEffect, useState } from 'react'
import { api, NOTIFICATION_LABEL, type NotificationPref } from './api'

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
      <h2>Bildirim tercihleri</h2>
      <p className="muted">Hangi olaylardan uygulama içinde ve e-postayla haberdar olacağınızı seçin.</p>
      {error && <p className="error" role="alert">{error}</p>}
      <table className="grid prefs">
        <thead>
          <tr>
            <th>Olay</th>
            <th>Uygulama</th>
            <th>E-posta</th>
          </tr>
        </thead>
        <tbody>
          {prefs.map((p) => (
            <tr key={p.kind}>
              <td>{NOTIFICATION_LABEL[p.kind] ?? p.kind}</td>
              <td>
                <input type="checkbox" aria-label={`${NOTIFICATION_LABEL[p.kind]}: uygulama içi`} checked={p.in_app} onChange={(e) => void save({ ...p, in_app: e.target.checked })} />
              </td>
              <td>
                <input type="checkbox" aria-label={`${NOTIFICATION_LABEL[p.kind]}: e-posta`} checked={p.email} onChange={(e) => void save({ ...p, email: e.target.checked })} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
