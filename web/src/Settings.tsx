import { useState, type FormEvent } from 'react'
import { api, ApiError, type Me } from './api'
import FXRates from './FXRates'
import NotificationPrefs from './NotificationPrefs'
import ApiTokens from './ApiTokens'
import Users from './Users'
import Language from './Language'
import { t } from './i18n'

// Account settings: own password (FR-101); notification channels (FR-902); exchange rates (FR-606); user administration for admins (FR-105).
export default function Settings({ me }: { me: Me }) {
  const [form, setForm] = useState({ current: '', next: '', repeat: '' })
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm({ ...form, [k]: e.target.value })

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (form.next !== form.repeat) {
      setMsg({ ok: false, text: t('Yeni parolalar aynı değil.') })
      return
    }
    setBusy(true)
    setMsg(null)
    try {
      await api('POST', '/auth/password', { current_password: form.current, new_password: form.next })
      setForm({ current: '', next: '', repeat: '' })
      setMsg({ ok: true, text: t('Parolanız değiştirildi. Diğer cihazlardaki oturumlar kapatıldı.') })
    } catch (err) {
      if (err instanceof ApiError && err.code === 'invalid_current_password') setMsg({ ok: false, text: t('Mevcut parola hatalı.') })
      else if (err instanceof ApiError && err.field === 'new_password') setMsg({ ok: false, text: t('Yeni parola 10 ile 256 karakter arasında olmalı.') })
      else if (err instanceof ApiError && err.status === 429) setMsg({ ok: false, text: t('Çok fazla deneme yapıldı. Lütfen biraz sonra tekrar deneyin.') })
      else setMsg({ ok: false, text: err instanceof Error ? err.message : String(err) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="page">
      <form className="card settings-card" onSubmit={submit}>
        <h2>{t('Parola değiştir')}</h2>
        <label>
          {t('Mevcut parola')}
          <input type="password" value={form.current} onChange={set('current')} required autoComplete="current-password" />
        </label>
        <label>
          {t('Yeni parola')}
          <input type="password" value={form.next} onChange={set('next')} required minLength={10} autoComplete="new-password" />
        </label>
        <label>
          {t('Yeni parola (tekrar)')}
          <input type="password" value={form.repeat} onChange={set('repeat')} required minLength={10} autoComplete="new-password" />
        </label>
        {msg && (
          <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
            {msg.text}
          </p>
        )}
        <button className="primary" disabled={busy}>
          {t('Kaydet')}
        </button>
      </form>
      <Language signedIn />
      <NotificationPrefs />
      <FXRates me={me} />
      <ApiTokens me={me} />
      {me.user.role === 'admin' && <Users meId={me.user.id} />}
    </section>
  )
}
