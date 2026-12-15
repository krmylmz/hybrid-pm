import { useState, type FormEvent } from 'react'
import { api, ApiError, type Me } from './api'

// Sign-in (FR-101) and first-organization sign-up (FR-104).
export default function Login({ onSignedIn, notice }: { onSignedIn: (me: Me) => void; notice?: string }) {
  const [mode, setMode] = useState<'login' | 'signup' | 'forgot'>('login')
  const [info, setInfo] = useState<string | null>(notice ?? null)
  const [form, setForm] = useState({ tenant: '', tenant_name: '', email: '', password: '', display_name: '' })
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm({ ...form, [k]: e.target.value })

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError(null)
    setInfo(null)
    try {
      if (mode === 'forgot') {
        await api('POST', '/auth/password-reset', { tenant: form.tenant, email: form.email })
        setInfo('Bu bilgilere ait bir hesap varsa parola sıfırlama bağlantısı e-postayla gönderildi.')
        setMode('login')
        return
      }
      const me =
        mode === 'login'
          ? await api<Me>('POST', '/auth/login', { tenant: form.tenant, email: form.email, password: form.password })
          : await api<Me>('POST', '/auth/signup', {
              tenant_slug: form.tenant,
              tenant_name: form.tenant_name,
              email: form.email,
              password: form.password,
              display_name: form.display_name,
            })
      onSignedIn(me)
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) setError('Organizasyon, e-posta veya parola hatalı.')
      else if (err instanceof ApiError && err.status === 429) setError('Çok fazla deneme yapıldı. Lütfen biraz sonra tekrar deneyin.')
      else if (err instanceof ApiError && err.code === 'signup_disabled') setError('Bu sunucuda kayıt kapalı.')
      else setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth">
      <form className="card" onSubmit={submit}>
        <h1>Hybrid PM</h1>
        <label>
          Organizasyon
          <input value={form.tenant} onChange={set('tenant')} placeholder="acme" required autoComplete="organization" />
        </label>
        {mode === 'signup' && (
          <>
            <label>
              Organizasyon adı
              <input value={form.tenant_name} onChange={set('tenant_name')} required />
            </label>
            <label>
              Adınız
              <input value={form.display_name} onChange={set('display_name')} required autoComplete="name" />
            </label>
          </>
        )}
        <label>
          E-posta
          <input type="email" value={form.email} onChange={set('email')} required autoComplete="email" />
        </label>
        {mode !== 'forgot' && (
          <label>
            Parola
            <input
              type="password"
              value={form.password}
              onChange={set('password')}
              required
              minLength={mode === 'signup' ? 10 : undefined}
              autoComplete={mode === 'login' ? 'current-password' : 'new-password'}
            />
          </label>
        )}
        {info && <p className="info" role="status">{info}</p>}
        {error && <p className="error" role="alert">{error}</p>}
        <button className="primary" disabled={busy}>
          {mode === 'login' ? 'Giriş yap' : mode === 'signup' ? 'Organizasyon oluştur' : 'Sıfırlama bağlantısı gönder'}
        </button>
        {mode === 'login' && (
          <button type="button" className="link" onClick={() => setMode('forgot')}>
            Parolamı unuttum
          </button>
        )}
        <button type="button" className="link" onClick={() => setMode(mode === 'login' ? 'signup' : 'login')}>
          {mode === 'login' ? 'Yeni organizasyon oluştur' : 'Giriş ekranına dön'}
        </button>
      </form>
    </div>
  )
}
