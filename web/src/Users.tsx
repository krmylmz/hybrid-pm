import { Fragment, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, type UserAdmin } from './api'
import { useRoles } from './useRoles'
import { t } from './i18n'
import { builtin } from './i18n/server'

const STATUS_LABELS: Record<UserAdmin['status'], string> = { invited: t('Davet edildi'), active: t('Aktif'), disabled: t('Engellendi') }

// A readable random password the admin can pass on (letters and digits, no look-alikes).
function generatePassword(): string {
  const abc = 'abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789'
  const buf = new Uint32Array(14)
  crypto.getRandomValues(buf)
  return Array.from(buf, (n) => abc[n % abc.length]).join('')
}

type Open = { id: string; kind: 'password' | 'block' }

// User administration (FR-105, ADR 0046, ADR 0047): invite, change role,
// give someone a username and password (also when they never answered the
// invitation), reset it, block and unblock with a reason.
export default function Users({ meId }: { meId: string }) {
  const [users, setUsers] = useState<UserAdmin[]>([])
  const [roles] = useRoles()
  const [form, setForm] = useState({ email: '', display_name: '', role: '' })
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [open, setOpen] = useState<Open | null>(null)
  const [pw, setPw] = useState({ username: '', password: '', must_change: true })
  const [reason, setReason] = useState('')

  const load = () =>
    api<{ items: UserAdmin[] }>('GET', '/users')
      .then((r) => setUsers(r.items))
      .catch((e: unknown) => setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }))
  useEffect(() => {
    void load()
  }, [])
  const inviteRole = form.role || roles.find((r) => r.key === 'member')?.key || roles[0]?.key || ''

  const explain = (err: unknown) => {
    if (err instanceof ApiError && err.code === 'email_taken') return t('Bu e-postayla bir kullanıcı zaten var.')
    if (err instanceof ApiError && err.code === 'username_taken') return t('Bu kullanıcı adı başka bir kullanıcıda.')
    if (err instanceof ApiError && err.code === 'last_admin') return t('En az bir aktif kullanıcının rolü kullanıcıları ve rolleri yönetebilmeli.')
    if (err instanceof ApiError && err.field === 'email') return t('Geçerli bir e-posta girin.')
    if (err instanceof ApiError && err.field === 'username') return t('Kullanıcı adı 3-40 karakter olmalı: küçük harf, rakam, nokta, alt çizgi veya tire.')
    if (err instanceof ApiError && err.field === 'password') return t('Parola en az 10 karakter olmalı.')
    return err instanceof Error ? err.message : String(err)
  }

  async function invite(e: FormEvent) {
    e.preventDefault()
    setMsg(null)
    try {
      await api('POST', '/users', { ...form, role: inviteRole })
      setMsg({ ok: true, text: t('{email} adresine davet gönderildi.', { email: form.email }) })
      setForm({ email: '', display_name: '', role: form.role })
      await load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  async function patch(u: UserAdmin, body: Record<string, unknown>, done?: string) {
    setMsg(null)
    try {
      await api('PATCH', `/users/${u.id}`, body)
      setOpen(null)
      if (done) setMsg({ ok: true, text: done })
      await load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  async function resend(u: UserAdmin) {
    setMsg(null)
    try {
      await api('POST', `/users/${u.id}/resend-invite`, {})
      setMsg({ ok: true, text: t('{email} adresine davet yeniden gönderildi.', { email: u.email }) })
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  function toggle(u: UserAdmin, kind: Open['kind']) {
    setMsg(null)
    if (open?.id === u.id && open.kind === kind) return setOpen(null)
    setOpen({ id: u.id, kind })
    setPw({ username: u.username ?? '', password: generatePassword(), must_change: u.id !== meId })
    setReason(u.blocked_reason ?? '')
  }

  async function setPassword(e: FormEvent, u: UserAdmin) {
    e.preventDefault()
    setMsg(null)
    try {
      await api('POST', `/users/${u.id}/password`, { password: pw.password, username: pw.username, must_change: pw.must_change })
      setOpen(null)
      const login = pw.username.trim().toLowerCase() || u.email
      setMsg({ ok: true, text: t('{name} için parola kaydedildi. Giriş adı: {login} · Parola: {password}', { name: u.display_name, login, password: pw.password }) })
      await load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  return (
    <div className="settings-panel">
      <form className="inline-form" onSubmit={invite}>
        <input type="email" placeholder={t('E-posta')} value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} required />
        <input placeholder={t('Ad soyad')} value={form.display_name} onChange={(e) => setForm({ ...form, display_name: e.target.value })} required />
        <select aria-label={t('Rol')} value={inviteRole} onChange={(e) => setForm({ ...form, role: e.target.value })}>
          {roles.map((r) => (
            <option key={r.key} value={r.key}>
              {r.name}
            </option>
          ))}
        </select>
        <button className="primary">{t('Davet et')}</button>
      </form>
      <p className="muted small">{t('Davet e-postasına dönmeyen kullanıcılar için "Parola belirle" ile kullanıcı adı ve parola oluşturabilirsiniz; kullanıcı ilk girişte kendi parolasını seçer.')}</p>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      <table className="grid users-grid">
        <thead>
          <tr>
            <th>{t('Ad')}</th>
            <th>{t('Giriş')}</th>
            <th>{t('Rol')}</th>
            <th>{t('Durum')}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {users.map((u) => (
            <Fragment key={u.id}>
              <tr className={u.status === 'disabled' ? 'row-blocked' : undefined}>
                <td>{u.display_name}</td>
                <td>
                  {u.kind === 'service' ? (
                    <span className="muted">{t('Servis hesabı (API)')}</span>
                  ) : (
                    <>
                      {u.email}
                      {u.username && <div className="muted small">@{u.username}</div>}
                    </>
                  )}
                </td>
                <td>
                  <select aria-label={t('Rol')} value={u.role} disabled={u.status === 'disabled'} onChange={(e) => void patch(u, { role: e.target.value })}>
                    {!roles.some((r) => r.key === u.role) && <option value={u.role}>{builtin(u.role_name)}</option>}
                    {roles.map((r) => (
                      <option key={r.key} value={r.key}>
                        {r.name}
                      </option>
                    ))}
                  </select>
                </td>
                <td>
                  <span className={`ustatus ustatus-${u.status}`} style={{ marginLeft: 0 }}>{STATUS_LABELS[u.status]}</span>
                  {u.status === 'disabled' && u.blocked_reason && <div className="muted small">{u.blocked_reason}</div>}
                  {u.must_change_password && u.status === 'active' && <div className="muted small">{t('İlk girişte parola değiştirecek')}</div>}
                </td>
                <td className="actions-cell">
                  {u.status === 'invited' && (
                    <button className="link" onClick={() => void resend(u)}>
                      {t('Daveti yeniden gönder')}
                    </button>
                  )}
                  {u.kind !== 'service' && u.status !== 'disabled' && (
                    <button className="link" aria-expanded={open?.id === u.id && open.kind === 'password'} onClick={() => toggle(u, 'password')}>
                      {u.status === 'invited' ? t('Parola belirle') : t('Parolayı sıfırla')}
                    </button>
                  )}
                  {u.id !== meId && u.status !== 'disabled' && (
                    <button className="link danger" aria-expanded={open?.id === u.id && open.kind === 'block'} onClick={() => toggle(u, 'block')}>
                      {t('Engelle')}
                    </button>
                  )}
                  {u.status === 'disabled' && (
                    <button className="link" onClick={() => void patch(u, { status: 'active' }, t('{name} kullanıcısının engeli kaldırıldı.', { name: u.display_name }))}>
                      {t('Engeli kaldır')}
                    </button>
                  )}
                </td>
              </tr>
              {open?.id === u.id && (
                <tr className="row-editor">
                  <td colSpan={5}>
                    {open.kind === 'password' ? (
                      <form className="inline-form" onSubmit={(e) => void setPassword(e, u)}>
                        <label>
                          {t('Kullanıcı adı (isteğe bağlı)')}
                          <input value={pw.username} onChange={(e) => setPw({ ...pw, username: e.target.value })} placeholder={t('ör. ali.yilmaz')} maxLength={40} autoComplete="off" />
                        </label>
                        <label>
                          {t('Parola')}
                          <span className="pw-field">
                            <input value={pw.password} onChange={(e) => setPw({ ...pw, password: e.target.value })} minLength={10} required autoComplete="new-password" />
                            <button type="button" className="link" onClick={() => setPw({ ...pw, password: generatePassword() })}>
                              {t('Yeni üret')}
                            </button>
                          </span>
                        </label>
                        <label className="check">
                          <input type="checkbox" checked={pw.must_change} onChange={(e) => setPw({ ...pw, must_change: e.target.checked })} />
                          {t('İlk girişte değiştirsin')}
                        </label>
                        <button className="primary">{t('Kaydet')}</button>
                        <button type="button" onClick={() => setOpen(null)}>
                          {t('Vazgeç')}
                        </button>
                        <p className="muted small">{u.status === 'invited' ? t('Kullanıcı aktif olur, e-postadaki davet bağlantısı geçersizleşir.') : t('Eski parola ve açık oturumlar geçersizleşir.')}</p>
                      </form>
                    ) : (
                      <form
                        className="inline-form"
                        onSubmit={(e) => {
                          e.preventDefault()
                          void patch(u, { status: 'disabled', blocked_reason: reason }, t('{name} engellendi.', { name: u.display_name }))
                        }}
                      >
                        <label className="grow">
                          {t('Engelleme nedeni (isteğe bağlı)')}
                          <input value={reason} onChange={(e) => setReason(e.target.value)} maxLength={500} />
                        </label>
                        <button className="primary danger">{t('Engelle')}</button>
                        <button type="button" onClick={() => setOpen(null)}>
                          {t('Vazgeç')}
                        </button>
                        <p className="muted small">{t('Kullanıcının oturumları kapanır, giriş yapamaz ve API token\'ları çalışmaz. Yalnızca bir projeden engellemek için projenin Ekip sekmesini kullanın.')}</p>
                      </form>
                    )}
                  </td>
                </tr>
              )}
            </Fragment>
          ))}
        </tbody>
      </table>
    </div>
  )
}
