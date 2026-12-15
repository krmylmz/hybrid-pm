import { useState, type FormEvent } from 'react'
import { api, ApiError } from './api'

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
      setError('Parolalar aynı değil.')
      return
    }
    setBusy(true)
    setError(null)
    try {
      await api('POST', '/auth/password-reset/confirm', { token, password })
      onDone('Parolanız değiştirildi. Yeni parolanızla giriş yapın.')
    } catch (err) {
      if (err instanceof ApiError && err.field === 'token') setError('Bağlantı geçersiz ya da süresi dolmuş. Yeni bir sıfırlama isteyin.')
      else if (err instanceof ApiError && err.field === 'password') setError('Parola 10 ile 256 karakter arasında olmalı.')
      else if (err instanceof ApiError && err.status === 429) setError('Çok fazla deneme yapıldı. Lütfen biraz sonra tekrar deneyin.')
      else setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth">
      <form className="card" onSubmit={submit}>
        <h1>Yeni parola</h1>
        <label>
          Yeni parola
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={10} autoComplete="new-password" />
        </label>
        <label>
          Yeni parola (tekrar)
          <input type="password" value={repeat} onChange={(e) => setRepeat(e.target.value)} required minLength={10} autoComplete="new-password" />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <button className="primary" disabled={busy}>
          Parolayı değiştir
        </button>
        <button type="button" className="link" onClick={() => onDone('')}>
          Giriş ekranına dön
        </button>
      </form>
    </div>
  )
}
