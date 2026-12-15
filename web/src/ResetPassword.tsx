import { useState, type FormEvent } from 'react'
import { api, ApiError } from './api'
import { t } from './i18n'

// Sets a new password from an e-mailed link (FR-101). The token is in the
// URL fragment (#token=...), which is never sent to the server in requests.
export default function ResetPassword({ token, onDone }: { token: string; onDone: (notice: string) => void }) {
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (password !== repeat) {
      setError(t('Parolalar aynı değil.'))
      return
    }
    setBusy(true)
    setError(null)
    try {
      await api('POST', '/auth/password-reset/confirm', { token, password })
      onDone(t('Parolanız değiştirildi. Yeni parolanızla giriş yapın.'))
    } catch (err) {
      if (err instanceof ApiError && err.field === 'token') setError(t('Bağlantı geçersiz ya da süresi dolmuş. Yeni bir sıfırlama isteyin.'))
      else if (err instanceof ApiError && err.field === 'password') setError(t('Parola 10 ile 256 karakter arasında olmalı.'))
      else if (err instanceof ApiError && err.status === 429) setError(t('Çok fazla deneme yapıldı. Lütfen biraz sonra tekrar deneyin.'))
      else setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth">
      <form className="card" onSubmit={submit}>
        <h1>{t('Yeni parola')}</h1>
        <label>
          {t('Yeni parola')}
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={10} autoComplete="new-password" />
        </label>
        <label>
          {t('Yeni parola (tekrar)')}
          <input type="password" value={repeat} onChange={(e) => setRepeat(e.target.value)} required minLength={10} autoComplete="new-password" />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <button className="primary" disabled={busy}>
          {t('Parolayı değiştir')}
        </button>
        <button type="button" className="link" onClick={() => onDone('')}>
          {t('Giriş ekranına dön')}
        </button>
      </form>
    </div>
  )
}
