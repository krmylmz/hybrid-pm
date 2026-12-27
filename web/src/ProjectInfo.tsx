import { useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, can, CURRENCIES, type ApprovalRules, type Calendar, type Me, type Portfolio, type Project, type UserAdmin as User } from './api'
import { t, dmy } from './i18n'

// Project info ("Künye", pilot feedback): the settings that affect the whole
// project in one place: name, methodology, status, health, start / finish,
// customer, owner, portfolio, calendar and currencies (FR-202, FR-204).
// Managers edit; everyone with access reads. Changing the currency keeps every
// stored amount in its own currency; reports convert with the FX table
// (ADR 0034), so the screen asks before saving it.

type Form = {
  name: string
  methodology: Project['methodology']
  status: Project['status']
  health: '' | 'green' | 'amber' | 'red'
  start_date: string
  finish_date: string
  customer_name: string
  owner_id: string
  portfolio_id: string
  calendar_id: string
  currency: string
  reporting_currency: string
}

const STATUS_LABEL: Record<Project['status'], string> = { planned: t('Planlandı'), active: t('Aktif'), on_hold: t('Beklemede'), closed: t('Kapandı') }
const HEALTH_LABEL = { green: t('Yeşil'), amber: t('Sarı'), red: t('Kırmızı') }
const METHOD_LABEL: Record<Project['methodology'], string> = { hybrid: t('Hibrit'), waterfall: t('Waterfall'), agile: t('Agile') }

function formOf(p: Project): Form {
  return {
    name: p.name,
    methodology: p.methodology,
    status: p.status,
    health: p.health ?? '',
    start_date: p.start_date ?? '',
    finish_date: p.finish_date ?? '',
    customer_name: p.customer_name ?? '',
    owner_id: p.owner_id ?? '',
    portfolio_id: p.portfolio_id ?? '',
    calendar_id: p.calendar_id ?? '',
    currency: p.currency,
    reporting_currency: p.reporting_currency,
  }
}

export default function ProjectInfo({ me, project, onSaved }: { me: Me; project: Project; onSaved: (p: Project) => void }) {
  const canManage = project.access === 'manage' && !project.archived_at
  const [form, setForm] = useState<Form>(() => formOf(project))
  const [users, setUsers] = useState<User[]>([])
  const [portfolios, setPortfolios] = useState<Portfolio[]>([])
  const [calendars, setCalendars] = useState<Calendar[]>([])
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  // Approvals that go to the program or portfolio manager pin the project's place (ADR 0055).
  const [pinned, setPinned] = useState(false)
  useEffect(() => {
    if (can(me, 'portfolios.manage')) return
    api<ApprovalRules>('GET', `/projects/${project.key}/approval-rules`)
      .then((r) => setPinned(r.portfolio_locked))
      .catch(() => undefined)
  }, [me, project.key])

  useEffect(() => {
    api<{ items: User[] }>('GET', '/users').then((r) => setUsers(r.items)).catch(() => setUsers([]))
    api<{ items: Portfolio[] }>('GET', '/portfolios').then((r) => setPortfolios(r.items)).catch(() => setPortfolios([]))
    api<{ items: Calendar[] }>('GET', '/calendars').then((r) => setCalendars(r.items)).catch(() => setCalendars([]))
  }, [])

  const set = <K extends keyof Form>(k: K, v: Form[K]) => setForm({ ...form, [k]: v })
  const orig = formOf(project)
  const changed = (Object.keys(form) as (keyof Form)[]).filter((k) => form[k] !== orig[k])
  const currencyChanged = form.currency !== orig.currency

  async function save(e: FormEvent) {
    e.preventDefault()
    if (changed.length === 0) return
    if (currencyChanged && !window.confirm(t('Para birimi {from} → {to} olacak. Kayıtlı tutarlar (oranlar, zaman kayıtları, bütçe kalemleri, temel planlar) kendi para birimlerinde kalır; raporlar kur tablosuyla {to} cinsine çevrilir. Kur girilmemişse ilgili tutarlar uyarıyla eksik görünür. Devam edilsin mi?', { from: orig.currency, to: form.currency }))) return
    const body: Record<string, unknown> = {}
    const nullable = new Set<keyof Form>(['health', 'start_date', 'finish_date', 'customer_name', 'owner_id', 'portfolio_id', 'calendar_id'])
    for (const k of changed) body[k] = nullable.has(k) && form[k] === '' ? null : form[k]
    setBusy(true)
    setMsg(null)
    try {
      const p = await api<Project>('PATCH', `/projects/${project.key}`, body)
      setForm(formOf(p))
      onSaved(p)
      setMsg({ ok: true, text: currencyChanged ? t('Kaydedildi. Maliyet ve bütçe artık {currency} cinsinden; eksik kur varsa Ayarlar > Döviz kurlarından ekleyin.', { currency: p.currency }) : t('Kaydedildi.') })
    } catch (err) {
      if (err instanceof ApiError && err.field) setMsg({ ok: false, text: `${err.field}: ${err.message}` })
      else setMsg({ ok: false, text: err instanceof Error ? err.message : String(err) })
    } finally {
      setBusy(false)
    }
  }

  const dis = !canManage
  return (
    <form className="info-form" onSubmit={save}>
      {project.archived_at && <p className="info">{t('Proje arşivde; künye salt okunur.')}</p>}
      {!canManage && !project.archived_at && <p className="muted">{t('Künyeyi yalnızca proje yöneticileri, PMO ve yöneticiler değiştirebilir.')}</p>}
      <fieldset className="info-grid" disabled={dis}>
        <legend>{t('Genel')}</legend>
        <label>
          {t('Anahtar')}
          <input value={project.key} disabled title={t('Anahtar iş öğesi numaralarının parçasıdır; değiştirilemez.')} />
        </label>
        <label className="wide">
          {t('Proje adı')}
          <input value={form.name} onChange={(e) => set('name', e.target.value)} required maxLength={200} />
        </label>
        <label>
          {t('Metodoloji')}
          <select value={form.methodology} onChange={(e) => set('methodology', e.target.value as Form['methodology'])}>
            {(['hybrid', 'waterfall', 'agile'] as const).map((m) => (
              <option key={m} value={m}>
                {METHOD_LABEL[m]}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t('Durum')}
          <select value={form.status} onChange={(e) => set('status', e.target.value as Form['status'])}>
            {(['planned', 'active', 'on_hold', 'closed'] as const).map((s) => (
              <option key={s} value={s}>
                {STATUS_LABEL[s]}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t('Sağlık')}
          <select value={form.health} onChange={(e) => set('health', e.target.value as Form['health'])}>
            <option value="">{t('(belirtilmedi)')}</option>
            {(['green', 'amber', 'red'] as const).map((h) => (
              <option key={h} value={h}>
                {HEALTH_LABEL[h]}
              </option>
            ))}
          </select>
        </label>
        <label className="wide">
          {t('Müşteri')}
          <input value={form.customer_name} onChange={(e) => set('customer_name', e.target.value)} maxLength={200} />
        </label>
      </fieldset>

      <fieldset className="info-grid" disabled={dis}>
        <legend>{t('Takvim ve tarihler')}</legend>
        <label>
          {t('Başlangıç tarihi')}
          <input type="date" value={form.start_date} onChange={(e) => set('start_date', e.target.value)} />
          <span className="small muted">{t('Zamanlama bu tarihten başlar.')}</span>
        </label>
        <label>
          {t('Hedef bitiş')}
          <input type="date" value={form.finish_date} min={form.start_date || undefined} onChange={(e) => set('finish_date', e.target.value)} />
        </label>
        <label className="wide">
          {t('Çalışma takvimi')}
          <select value={form.calendar_id} onChange={(e) => set('calendar_id', e.target.value)}>
            <option value="">{t('Varsayılan takvim')}</option>
            {calendars.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
                {c.is_default ? t(' (varsayılan)') : ''}
              </option>
            ))}
          </select>
        </label>
      </fieldset>

      <fieldset className="info-grid" disabled={dis}>
        <legend>{t('Sahiplik')}</legend>
        <label className="wide">
          {t('Proje sahibi')}
          <select value={form.owner_id} onChange={(e) => set('owner_id', e.target.value)}>
            <option value="">{t('(yok)')}</option>
            {users
              .filter((u) => u.id === form.owner_id || u.can_write)
              .map((u) => (
                <option key={u.id} value={u.id}>
                  {u.display_name} ({u.email})
                </option>
              ))}
          </select>
          <span className="small muted">{t('Sahip, projenin yöneticilerine eklenir.')}</span>
        </label>
        <label className="wide">
          {t('Portföy / program')}
          <select value={form.portfolio_id} disabled={pinned} onChange={(e) => set('portfolio_id', e.target.value)}>
            <option value="">{t('(yok)')}</option>
            {portfolios.map((f) => (
              <option key={f.id} value={f.id}>
                {f.name}
                {f.owner ? ` (${f.owner})` : ''}
              </option>
            ))}
          </select>
          {pinned && <span className="small muted">{t('Bu projenin onayları program ya da portföy yöneticisine gidiyor; yerini yalnızca portföy tanımlayanlar değiştirebilir.')}</span>}
        </label>
      </fieldset>

      <fieldset className="info-grid" disabled={dis}>
        <legend>{t('Para birimi')}</legend>
        <label>
          {t('Proje para birimi')}
          <CurrencyInput id="pcur" value={form.currency} onChange={(v) => set('currency', v)} />
          <span className="small muted">{t('Maliyet, bütçe ve kazanılmış değer bu para biriminde gösterilir.')}</span>
        </label>
        <label>
          {t('Raporlama para birimi')}
          <CurrencyInput id="rcur" value={form.reporting_currency} onChange={(v) => set('reporting_currency', v)} />
        </label>
        {currencyChanged && (
          <p className="warn wide">
            {t('Para birimi değişince tutarlar yeniden hesaplanmaz, kur tablosuyla çevrilir. Temel planlar alındıkları günün kuruyla çevrilir.')}
          </p>
        )}
      </fieldset>

      <p className="small muted">{t('Oluşturulma: {date}', { date: dmy(project.created_at?.slice(0, 10) ?? null) })}</p>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {canManage && (
        <div className="inline-form">
          <button className="primary" disabled={busy || changed.length === 0}>
            {t('Kaydet')}
          </button>
          <button type="button" className="chip" disabled={busy || changed.length === 0} onClick={() => setForm(orig)}>
            {t('Vazgeç')}
          </button>
        </div>
      )}
    </form>
  )
}

// CurrencyInput: a three-letter code with the common ones offered.
export function CurrencyInput({ value, onChange, id }: { value: string; onChange: (v: string) => void; id?: string }) {
  return (
    <>
      <input
        aria-label={t('Para birimi')}
        list={`${id ?? 'cur'}-list`}
        value={value}
        size={5}
        maxLength={3}
        pattern="[A-Z]{3}"
        title={t('ISO 4217 kodu, ör. TRY, USD, EUR')}
        onChange={(e) => onChange(e.target.value.toUpperCase())}
        required
      />
      <datalist id={`${id ?? 'cur'}-list`}>
        {CURRENCIES.map((c) => (
          <option key={c} value={c} />
        ))}
      </datalist>
    </>
  )
}
