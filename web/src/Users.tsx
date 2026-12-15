import { useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, ROLE_LABELS, ROLES, type Role, type UserAdmin } from './api'

const STATUS_LABELS: Record<UserAdmin['status'], string> = { invited: 'Davet edildi', active: 'Aktif', disabled: 'Devre dışı' }

// User administration for admins (FR-105): invite, change role, disable.
export default function Users({ meId }: { meId: string }) {
  const [users, setUsers] = useState<UserAdmin[]>([])
  const [form, setForm] = useState({ email: '', display_name: '', role: 'member' as Role })
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const load = () =>
    api<{ items: UserAdmin[] }>('GET', '/users')
      .then((r) => setUsers(r.items))
      .catch((e: unknown) => setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }))
  useEffect(() => {
    void load()
  }, [])

  const explain = (err: unknown) => {
    if (err instanceof ApiError && err.code === 'email_taken') return 'Bu e-postayla bir kullanıcı zaten var.'
    if (err instanceof ApiError && err.code === 'last_admin') return 'Organizasyonda en az bir aktif yönetici kalmalı.'
    if (err instanceof ApiError && err.field === 'email') return 'Geçerli bir e-posta girin.'
    return err instanceof Error ? err.message : String(err)
  }

  async function invite(e: FormEvent) {
    e.preventDefault()
    setMsg(null)
    try {
      await api('POST', '/users', form)
      setMsg({ ok: true, text: `${form.email} adresine davet gönderildi.` })
      setForm({ email: '', display_name: '', role: 'member' })
      await load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  async function patch(u: UserAdmin, body: Partial<Pick<UserAdmin, 'role' | 'status'>>) {
    setMsg(null)
    try {
      await api('PATCH', `/users/${u.id}`, body)
      await load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  async function resend(u: UserAdmin) {
    setMsg(null)
    try {
      await api('POST', `/users/${u.id}/resend-invite`, {})
      setMsg({ ok: true, text: `${u.email} adresine davet yeniden gönderildi.` })
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  return (
    <>
      <h2>Kullanıcılar</h2>
      <form className="inline-form" onSubmit={invite}>
        <input type="email" placeholder="E-posta" value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} required />
        <input placeholder="Ad soyad" value={form.display_name} onChange={(e) => setForm({ ...form, display_name: e.target.value })} required />
        <select value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as Role })}>
          {ROLES.map((r) => (
            <option key={r} value={r}>
              {ROLE_LABELS[r]}
            </option>
          ))}
        </select>
        <button className="primary">Davet et</button>
      </form>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      <table className="grid">
        <thead>
          <tr>
            <th>Ad</th>
            <th>E-posta</th>
            <th>Rol</th>
            <th>Durum</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {users.map((u) => (
            <tr key={u.id}>
              <td>{u.display_name}</td>
              <td>{u.kind === 'service' ? <span className="muted">Servis hesabı (API)</span> : u.email}</td>
              <td>
                <select value={u.role} disabled={u.status === 'disabled'} onChange={(e) => void patch(u, { role: e.target.value as Role })}>
                  {ROLES.map((r) => (
                    <option key={r} value={r}>
                      {ROLE_LABELS[r]}
                    </option>
                  ))}
                </select>
              </td>
              <td>{STATUS_LABELS[u.status]}</td>
              <td className="row-actions">
                {u.status === 'invited' && (
                  <button className="link" onClick={() => void resend(u)}>
                    Daveti yeniden gönder
                  </button>
                )}
                {u.id !== meId && u.status !== 'disabled' && (
                  <button className="link" onClick={() => void patch(u, { status: 'disabled' })}>
                    Devre dışı bırak
                  </button>
                )}
                {u.status === 'disabled' && (
                  <button className="link" onClick={() => void patch(u, { status: 'active' })}>
                    Etkinleştir
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  )
}
