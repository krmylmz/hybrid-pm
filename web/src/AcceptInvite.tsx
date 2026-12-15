import { useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, type InviteInfo, type Me } from './api'
import { t } from './i18n'

// Accepts an e-mailed invitation (FR-105): set a password, then signed in.
export default function AcceptInvite({ token, onDone }: { token: string; onDone: (me: Me | null) => void }) {
  const [info, setInfo] = useState<InviteInfo | null>(null)
  const [invalid, setInvalid] = useState(false)
  const [form, setForm] = useState({ display_name: '', password: '', repeat: '' })
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm({ ...form, [k]: e.target.value })

  useEffect(() => {
    api<InviteInfo>('POST', '/auth/invite/inspect', { token })
      .then((i) => {
        setInfo(i)
        setForm((f) => ({ ...f, display_name: i.display_name }))
      })
      .catch(() => setInvalid(true))
  }, [token])

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (form.password !== form.repeat) {
      setError(t('Parolalar aynı değil.'))
      return
    }
    setBusy(true)
    setError(null)
    try {
      const me = await api<Me>('POST', '/auth/invite/accept', { token, password: form.password, display_name: form.display_name })
      onDone(me)
    } catch (err) {
      if (err instanceof ApiError && err.field === 'token') setInvalid(true)
      else if (err instanceof ApiError && err.field === 'password') setError(t('Parola 10 ile 256 karakter arasında olmalı.'))
      else setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  if (invalid)
    return (
      <div className="auth">
        <div className="card">
          <h1>{t('Davet geçersiz')}</h1>
          <p>{t('Bu davet bağlantısı geçersiz, kullanılmış ya da süresi dolmuş. Yöneticinizden yeni bir davet isteyin.')}</p>
          <button className="link" onClick={() => onDone(null)}>
            {t('Giriş ekranına dön')}
          </button>
        </div>
      </div>
    )
  if (!info) return null

  return (
    <div className="auth">
      <form className="card" onSubmit={submit}>
        <h1>{info.tenant_name}</h1>
        <p>
          {info.invited_by ? t('{invited_by} sizi davet etti. ', { invited_by: info.invited_by }) : ''}{t('Hesabınız:')}{' '}<strong>{info.email}</strong>{' '}{t('(organizasyon: {tenant_slug})', { tenant_slug: info.tenant_slug })}
        </p>
        <label>
          {t('Adınız')}
          <input value={form.display_name} onChange={set('display_name')} required autoComplete="name" />
        </label>
        <label>
          {t('Parola')}
          <input type="password" value={form.password} onChange={set('password')} required minLength={10} autoComplete="new-password" />
        </label>
        <label>
          {t('Parola (tekrar)')}
          <input type="password" value={form.repeat} onChange={set('repeat')} required minLength={10} autoComplete="new-password" />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <button className="primary" disabled={busy}>
          {t('Daveti kabul et')}
        </button>
      </form>
    </div>
  )
}
