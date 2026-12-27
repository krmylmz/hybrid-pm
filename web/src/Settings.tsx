import { useState, type FormEvent, type ReactNode } from 'react'
import { api, ApiError, can, type Me } from './api'
import FXRates from './FXRates'
import NotificationPrefs from './NotificationPrefs'
import ApiTokens from './ApiTokens'
import Users from './Users'
import Roles from './Roles'
import BillingTemplates from './BillingTemplates'
import PerDiem from './PerDiem'
import { ThemePicker } from './theme'
import Language from './Language'
import TimePeriods from './TimePeriods'
import ApprovalRules from './ApprovalRules'
import { t } from './i18n'
import { builtin } from './i18n/server'

// Settings (FR-101, FR-105, FR-606, FR-902, FR-1002, FR-1102): a left-hand
// menu of sections, personal ones first, then the organisation's. The open
// section is remembered per browser.

type SectionId = 'profile' | 'security' | 'notifications' | 'api' | 'organization' | 'users' | 'roles' | 'approvals' | 'fx' | 'time' | 'billing' | 'perdiem'
type Section = { id: SectionId; group: 'me' | 'org'; label: string; title: string; desc: string; icon: string; show?: (me: Me) => boolean }

const SECTIONS: Section[] = [
  { id: 'profile', group: 'me', icon: '👤', label: t('Profil'), title: t('Profil'), desc: t('Adınız, hesabınız ve arayüz dili.') },
  { id: 'security', group: 'me', icon: '🔒', label: t('Güvenlik'), title: t('Güvenlik'), desc: t('Parolanızı değiştirin. Değişiklikten sonra diğer cihazlardaki oturumlar kapanır.') },
  { id: 'notifications', group: 'me', icon: '🔔', label: t('Bildirimler'), title: t('Bildirim tercihleri'), desc: t('Hangi olaylardan uygulama içinde ve e-postayla haberdar olacağınızı seçin.') },
  { id: 'api', group: 'me', icon: '🔑', label: t('API erişimi'), title: t('API token\'ları'), desc: t('Betikler ve entegrasyonlar için kişisel erişim anahtarları.') },
  { id: 'organization', group: 'org', icon: '🏢', label: t('Organizasyon'), title: t('Organizasyon'), desc: t('Kiracı bilgileri ve para birimleri.') },
  { id: 'users', group: 'org', icon: '👥', label: t('Kullanıcılar'), title: t('Kullanıcılar'), desc: t('Davet, rol, kullanıcı adı ve parola, engelleme.'), show: (me) => can(me, 'users.manage') },
  { id: 'roles', group: 'org', icon: '🛡', label: t('Roller ve yetkiler'), title: t('Roller ve yetkiler'), desc: t('Rolleri ekleyin, yeniden adlandırın, silin; her rolün hangi ekran ve işlevleri kullanacağını işaretleyin. Değişiklik o roldeki kullanıcılara hemen uygulanır.'), show: (me) => can(me, 'roles.manage') },
  { id: 'approvals', group: 'org', icon: '✅', label: t('Onay kuralları'), title: t('Onay kuralları'), desc: t('Zaman, bütçe, hakediş ve dönem kapama onaylarını kimin vereceği: proje, program ya da portföy yöneticisi veya yetkili roller.'), show: (me) => can(me, 'approvals.manage') },
  { id: 'time', group: 'org', icon: '🗓', label: t('Zaman politikası'), title: t('Zaman politikası'), desc: t('Ay kapanışı ve fazla mesai kuralları: biten ayı kilitleyin, fazla mesainin nasıl sayılacağını belirleyin.'), show: (me) => can(me, 'period.close') },
  { id: 'billing', group: 'org', icon: '🧾', label: t('Hakediş şablonları'), title: t('Hakediş şablonları'), desc: t('Projelerin Hakediş sekmesinde uygulanabilen ödeme planı şablonları: avans, ara ve kesin hakediş oranları.'), show: (me) => can(me, 'billing.templates') },
  { id: 'fx', group: 'org', icon: '💱', label: t('Döviz kurları'), title: t('Döviz kurları'), desc: t('Maliyet ve bütçe çevrimlerinde kullanılan elle girilen kurlar.') },
  { id: 'perdiem', group: 'org', icon: '✈', label: t('Harcırah'), title: t('Harcırah tutarları'), desc: t('İş seyahatlerinde ülkeye göre günlük harcırah.') },
]

const KEY = 'hpm.settings.section'

function initial(me: Me): SectionId {
  try {
    const v = localStorage.getItem(KEY)
    const s = SECTIONS.find((x) => x.id === v)
    if (s && (!s.show || s.show(me))) return s.id
  } catch {
    // storage blocked
  }
  return 'profile'
}

export default function Settings({ me, onMe }: { me: Me; onMe: (me: Me) => void }) {
  const [active, setActive] = useState<SectionId>(() => initial(me))
  const visible = SECTIONS.filter((s) => !s.show || s.show(me))
  const current = visible.find((s) => s.id === active) ?? visible[0]
  const pick = (id: SectionId) => {
    setActive(id)
    try {
      localStorage.setItem(KEY, id)
    } catch {
      // storage blocked
    }
  }
  const group = (g: Section['group'], title: string) => (
    <>
      <div className="settings-group">{title}</div>
      {visible
        .filter((s) => s.group === g)
        .map((s) => (
          <button key={s.id} className={s.id === current.id ? 'settings-link active' : 'settings-link'} aria-current={s.id === current.id ? 'page' : undefined} onClick={() => pick(s.id)}>
            <span aria-hidden>{s.icon}</span>
            {s.label}
          </button>
        ))}
    </>
  )
  let body: ReactNode
  switch (current.id) {
    case 'profile':
      body = <Profile me={me} onMe={onMe} />
      break
    case 'security':
      body = <Password />
      break
    case 'notifications':
      body = <NotificationPrefs />
      break
    case 'api':
      body = <ApiTokens me={me} />
      break
    case 'organization':
      body = <Organization me={me} />
      break
    case 'users':
      body = <Users meId={me.user.id} />
      break
    case 'roles':
      body = <Roles />
      break
    case 'billing':
      body = <BillingTemplates canManage />
      break
    case 'fx':
      body = <FXRates me={me} />
      break
    case 'perdiem':
      body = <PerDiem me={me} />
      break
    case 'approvals':
      body = <ApprovalRules />
      break
    case 'time':
      body = <TimePeriods me={me} />
      break
  }
  return (
    <section className="page settings">
      <nav className="settings-nav" aria-label={t('Ayar bölümleri')}>
        {group('me', t('Hesabım'))}
        {group('org', t('Organizasyon'))}
      </nav>
      <div className="settings-body">
        <header className="settings-head">
          <h2>{current.title}</h2>
          <p className="muted">{current.desc}</p>
        </header>
        {body}
      </div>
    </section>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="settings-field">
      <div className="settings-field-label">{label}</div>
      <div>{children}</div>
    </div>
  )
}

function Profile({ me, onMe }: { me: Me; onMe: (me: Me) => void }) {
  const [name, setName] = useState(me.user.display_name)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  async function save(e: FormEvent) {
    e.preventDefault()
    setMsg(null)
    try {
      onMe(await api<Me>('PATCH', '/auth/me', { display_name: name }))
      setMsg({ ok: true, text: t('Kaydedildi.') })
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : String(err) })
    }
  }
  return (
    <div className="settings-stack">
      <form className="settings-panel settings-form" onSubmit={save}>
        <label>
          {t('Görünen ad')}
          <input value={name} onChange={(e) => setName(e.target.value)} required maxLength={200} />
        </label>
        <Field label={t('E-posta')}>{me.user.email}</Field>
        {me.user.username && <Field label={t('Kullanıcı adı')}>{me.user.username}</Field>}
        <Field label={t('Rol')}>{builtin(me.user.role_name) ?? me.user.role}</Field>
        {msg && (
          <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
            {msg.text}
          </p>
        )}
        <div>
          <button className="primary" disabled={name.trim() === '' || name === me.user.display_name}>
            {t('Kaydet')}
          </button>
        </div>
      </form>
      <h3 className="settings-sub">{t('Renk teması')}</h3>
      <ThemePicker me={me} onMe={onMe} />
      <h3 className="settings-sub">{t('Dil')}</h3>
      <Language signedIn />
    </div>
  )
}

export function Password({ onDone }: { onDone?: () => void }) {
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
      onDone?.()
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
    <form className="settings-panel settings-form" onSubmit={submit}>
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
      <p className="muted small">{t('En az 10 karakter. Uzun bir parola cümlesi kısa ve karmaşık bir paroladan daha güvenlidir.')}</p>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      <div>
        <button className="primary" disabled={busy}>
          {t('Parolayı değiştir')}
        </button>
      </div>
    </form>
  )
}

function Organization({ me }: { me: Me }) {
  return (
    <div className="settings-panel settings-form">
      <Field label={t('Ad')}>{me.tenant.name}</Field>
      <Field label={t('Kısa ad (giriş için)')}>
        <code>{me.tenant.slug}</code>
      </Field>
      <Field label={t('Ana para birimi')}>{me.tenant.base_currency}</Field>
      <Field label={t('Raporlama para birimi')}>{me.tenant.reporting_currency}</Field>
      <p className="muted small">{t('Projeler kendi para birimini Künye sekmesinden seçer; tutarlar döviz kurlarıyla çevrilir.')}</p>
    </div>
  )
}
