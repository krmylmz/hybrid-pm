import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, can, type ApiToken, type Me, type UserAdmin } from './api'
import { ADMIN_ONLY, useRoles } from './useRoles'
import { t, locale } from './i18n'

const day = (s: string) => new Date(s).toLocaleDateString(locale)

// API tokens (FR-1002): personal tokens for scripts and integrations, and
// for admins service accounts with their own tokens. The secret is shown once.
export default function ApiTokens({ me }: { me: Me }) {
  const isAdmin = can(me, 'tokens.all')
  const [allRoles] = useRoles(isAdmin)
  const svcRoles = allRoles.filter((r) => !r.permissions.some((p) => ADMIN_ONLY.includes(p)))
  const [tokens, setTokens] = useState<ApiToken[]>([])
  const [services, setServices] = useState<UserAdmin[]>([])
  const [form, setForm] = useState({ name: '', scope: 'read', days: 90, user_id: '' })
  const [svcForm, setSvcForm] = useState({ display_name: '', role: 'member' })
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

  async function revoke(tok: ApiToken) {
    setError(null)
    try {
      await api('DELETE', `/api-tokens/${tok.id}`)
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  return (
    <div className="settings-panel">
      <p className="muted">
        {t('Betikler ve entegrasyonlar')}{' '}<code>{'Authorization: Bearer <token>'}</code>{' '}{t('başlığıyla API\'yi kullanır. Token, sahibinin yetkileriyle çalışır; "okuma" kapsamı yalnızca veri okur.')}
      </p>
      {error && <p className="error" role="alert">{error}</p>}
      {secret && (
        <div className="token-secret" role="status">
          <strong>{t('Yeni token (yalnızca şimdi gösteriliyor, saklayın):')}</strong>
          <code>{secret}</code>
          <span>
            <button type="button" onClick={() => void navigator.clipboard?.writeText(secret)}>
              {t('Kopyala')}
            </button>{' '}
            <button type="button" className="link" onClick={() => setSecret(null)}>
              {t('Kapat')}
            </button>
          </span>
        </div>
      )}
      <form className="inline-form" onSubmit={create}>
        <input aria-label={t('Token adı')} placeholder={t('Ad (ör. Raporlama betiği)')} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required maxLength={100} />
        <select aria-label={t('Kapsam')} value={form.scope} onChange={(e) => setForm({ ...form, scope: e.target.value })}>
          <option value="read">{t('Okuma')}</option>
          <option value="write">{t('Okuma ve yazma')}</option>
        </select>
        <select aria-label={t('Geçerlilik')} value={form.days} onChange={(e) => setForm({ ...form, days: Number(e.target.value) })}>
          {[30, 90, 180, 365].map((d) => (
            <option key={d} value={d}>
              {d}{' '}{t('gün')}
            </option>
          ))}
        </select>
        {isAdmin && (
          <select aria-label={t('Sahibi')} value={form.user_id} onChange={(e) => setForm({ ...form, user_id: e.target.value })}>
            <option value="">{t('Benim için')}</option>
            {services.map((s) => (
              <option key={s.id} value={s.id}>
                {t('Servis:')}{' '}{s.display_name}
              </option>
            ))}
          </select>
        )}
        <button className="primary">{t('Token oluştur')}</button>
      </form>
      {tokens.length === 0 ? (
        <p className="muted">{t('Henüz token yok.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Ad')}</th>
              <th>{t('Önek')}</th>
              {isAdmin && <th>{t('Sahibi')}</th>}
              <th>{t('Kapsam')}</th>
              <th>{t('Son geçerlilik')}</th>
              <th>{t('Son kullanım')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {tokens.map((tok) => {
              const expired = new Date(tok.expires_at) < new Date()
              return (
                <tr key={tok.id} className={tok.revoked_at || expired ? 'muted' : ''}>
                  <td>{tok.name}</td>
                  <td>
                    <code>{tok.prefix}…</code>
                  </td>
                  {isAdmin && <td>{tok.user_kind === 'service' ? t('Servis: {user}', { user: tok.user }) : tok.user}</td>}
                  <td>{tok.scope === 'write' ? t('Okuma ve yazma') : t('Okuma')}</td>
                  <td>{day(tok.expires_at)}</td>
                  <td>{tok.last_used_at ? day(tok.last_used_at) : '—'}</td>
                  <td>
                    {tok.revoked_at ? (
                      t('İptal edildi')
                    ) : expired ? (
                      t('Süresi doldu')
                    ) : (
                      <button className="link" onClick={() => void revoke(tok)}>
                        {t('İptal et')}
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
          <input aria-label={t('Servis hesabı adı')} placeholder={t('Yeni servis hesabı (ör. CI, ERP aktarımı)')} value={svcForm.display_name} onChange={(e) => setSvcForm({ ...svcForm, display_name: e.target.value })} required maxLength={200} />
          <select aria-label={t('Servis hesabı rolü')} value={svcForm.role} onChange={(e) => setSvcForm({ ...svcForm, role: e.target.value })}>
            {svcRoles.map((r) => (
              <option key={r.key} value={r.key}>
                {r.name}
              </option>
            ))}
          </select>
          <button>{t('Servis hesabı ekle')}</button>
        </form>
      )}
    </div>
  )
}
