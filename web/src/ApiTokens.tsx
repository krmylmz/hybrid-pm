import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ROLE_LABELS, type ApiToken, type Me, type Role, type UserAdmin } from './api'

const day = (s: string) => new Date(s).toLocaleDateString('tr-TR')

// API tokens (FR-1002): personal tokens for scripts and integrations, and
// for admins service accounts with their own tokens. The secret is shown once.
export default function ApiTokens({ me }: { me: Me }) {
  const isAdmin = me.user.role === 'admin'
  const [tokens, setTokens] = useState<ApiToken[]>([])
  const [services, setServices] = useState<UserAdmin[]>([])
  const [form, setForm] = useState({ name: '', scope: 'read', days: 90, user_id: '' })
  const [svcForm, setSvcForm] = useState({ display_name: '', role: 'member' as Role })
  const [secret, setSecret] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    api<{ items: ApiToken[] }>('GET', '/api-tokens')
      .then((r) => setTokens(r.items))
      .catch((e: Error) => setError(e.message))
    if (isAdmin)
      api<{ items: UserAdmin[] }>('GET', '/users')
        .then((r) => setServices(r.items.filter((u) => u.kind === 'service' && u.status === 'active')))
        .catch(() => setServices([]))
  }, [isAdmin])
  useEffect(load, [load])

  async function create(e: FormEvent) {
    e.preventDefault()
    setError(null)
    try {
      const r = await api<{ token: string }>('POST', '/api-tokens', { name: form.name, scope: form.scope, expires_in_days: Number(form.days), user_id: form.user_id || undefined })
      setSecret(r.token)
      setForm({ ...form, name: '' })
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  async function createService(e: FormEvent) {
    e.preventDefault()
    setError(null)
    try {
      const u = await api<UserAdmin>('POST', '/service-accounts', svcForm)
      setSvcForm({ display_name: '', role: 'member' })
      setForm({ ...form, user_id: u.id })
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  async function revoke(t: ApiToken) {
    setError(null)
    try {
      await api('DELETE', `/api-tokens/${t.id}`)
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  return (
    <div className="card wide-card">
      <h2>API token'ları</h2>
      <p className="muted">
        Betikler ve entegrasyonlar <code>Authorization: Bearer &lt;token&gt;</code> başlığıyla API'yi kullanır. Token, sahibinin yetkileriyle çalışır; "okuma" kapsamı yalnızca veri okur.
      </p>
      {error && <p className="error" role="alert">{error}</p>}
      {secret && (
        <div className="token-secret" role="status">
          <strong>Yeni token (yalnızca şimdi gösteriliyor, saklayın):</strong>
          <code>{secret}</code>
          <span>
            <button type="button" onClick={() => void navigator.clipboard?.writeText(secret)}>
              Kopyala
            </button>{' '}
            <button type="button" className="link" onClick={() => setSecret(null)}>
              Kapat
            </button>
          </span>
        </div>
      )}
      <form className="inline-form" onSubmit={create}>
        <input aria-label="Token adı" placeholder="Ad (ör. Raporlama betiği)" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required maxLength={100} />
        <select aria-label="Kapsam" value={form.scope} onChange={(e) => setForm({ ...form, scope: e.target.value })}>
          <option value="read">Okuma</option>
          <option value="write">Okuma ve yazma</option>
        </select>
        <select aria-label="Geçerlilik" value={form.days} onChange={(e) => setForm({ ...form, days: Number(e.target.value) })}>
          {[30, 90, 180, 365].map((d) => (
            <option key={d} value={d}>
              {d} gün
            </option>
          ))}
        </select>
        {isAdmin && (
          <select aria-label="Sahibi" value={form.user_id} onChange={(e) => setForm({ ...form, user_id: e.target.value })}>
            <option value="">Benim için</option>
            {services.map((s) => (
              <option key={s.id} value={s.id}>
                Servis: {s.display_name}
              </option>
            ))}
          </select>
        )}
        <button className="primary">Token oluştur</button>
      </form>
      {tokens.length === 0 ? (
        <p className="muted">Henüz token yok.</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Ad</th>
              <th>Önek</th>
              {isAdmin && <th>Sahibi</th>}
              <th>Kapsam</th>
              <th>Bitiş</th>
              <th>Son kullanım</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {tokens.map((t) => {
              const expired = new Date(t.expires_at) < new Date()
              return (
                <tr key={t.id} className={t.revoked_at || expired ? 'muted' : ''}>
                  <td>{t.name}</td>
                  <td>
                    <code>{t.prefix}…</code>
                  </td>
                  {isAdmin && <td>{t.user_kind === 'service' ? `Servis: ${t.user}` : t.user}</td>}
                  <td>{t.scope === 'write' ? 'Okuma ve yazma' : 'Okuma'}</td>
                  <td>{day(t.expires_at)}</td>
                  <td>{t.last_used_at ? day(t.last_used_at) : '—'}</td>
                  <td>
                    {t.revoked_at ? (
                      'İptal edildi'
                    ) : expired ? (
                      'Süresi doldu'
                    ) : (
                      <button className="link" onClick={() => void revoke(t)}>
                        İptal et
                      </button>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
      {isAdmin && (
        <form className="inline-form" onSubmit={createService}>
          <input aria-label="Servis hesabı adı" placeholder="Yeni servis hesabı (ör. CI, ERP aktarımı)" value={svcForm.display_name} onChange={(e) => setSvcForm({ ...svcForm, display_name: e.target.value })} required maxLength={200} />
          <select aria-label="Servis hesabı rolü" value={svcForm.role} onChange={(e) => setSvcForm({ ...svcForm, role: e.target.value as Role })}>
            {(['pmo', 'pm', 'member', 'viewer'] as Role[]).map((r) => (
              <option key={r} value={r}>
                {ROLE_LABELS[r]}
              </option>
            ))}
          </select>
          <button>Servis hesabı ekle</button>
        </form>
      )}
    </div>
  )
}
