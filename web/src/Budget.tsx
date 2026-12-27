import { useCallback, useEffect, useState, type FormEvent } from 'react'
import NumberInput from './NumberInput'
import { api, money, type BudgetChange, type BudgetFigures, type BudgetLevel, type BudgetLine, type ProjectBudget, type TravelKind, type WorkItem } from './api'
import { TRAVEL_KIND, TRAVEL_KINDS } from './travelText'
import { TravelTable } from './TravelTable'
import BudgetChanges from './BudgetChanges'
import { explainBudget } from './approvalText'
import { t, dmy, locale, num, pct as fmtPct } from './i18n'
import ExportButton from './ExportButton'
import { sheet } from './xlsx'

const LEVEL: Record<BudgetLevel, string> = { none: t('bütçe yok'), green: t('yolunda'), amber: t('uyarı'), red: t('aşım') }
const CATEGORY = { labor: t('İşçilik'), expense: t('İşçilik dışı') }
const pct = (v: number | null) => (v === null ? '—' : fmtPct(v.toLocaleString(locale)))

// category: labor, expense, or one of the travel headings (expense with travel_kind)
type LineForm = { work_item: string; category: 'labor' | 'expense' | TravelKind; label: string; amount: string; hours: string; currency: string; note: string }
const emptyForm: LineForm = { work_item: '', category: 'labor', label: '', amount: '', hours: '', currency: '', note: '' }

// Project and phase budget (FR-602) against planned cost and approved time
// (FR-604). Managers edit lines and thresholds; everyone in the project reads.
// A change the caller may not decide waits for approval (202, ADR 0055).
const typeOf = (l: BudgetLine) => (l.travel_kind ? `${t('Seyahat')} · ${TRAVEL_KIND[l.travel_kind]}` : CATEGORY[l.category])

export default function Budget({ projectKey, canManage }: { projectKey: string; canManage: boolean }) {
  const [b, setB] = useState<ProjectBudget | null>(null)
  const [items, setItems] = useState<WorkItem[]>([])
  const [form, setForm] = useState<LineForm>(emptyForm)
  const [editing, setEditing] = useState<string | null>(null)
  const [limits, setLimits] = useState({ warn: '', alert: '' })
  const [error, setError] = useState<string | null>(null)
  const [sent, setSent] = useState(false) // the last change went for approval
  const [stamp, setStamp] = useState(0)

  const load = useCallback(() => {
    api<ProjectBudget>('GET', `/projects/${projectKey}/budget`)
      .then((r) => {
        setB(r)
        setLimits({ warn: String(r.warn_pct), alert: String(r.alert_pct) })
      })
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  useEffect(load, [load])
  useEffect(() => {
    api<{ items: WorkItem[] }>('GET', `/projects/${projectKey}/work-items`)
      .then((r) => setItems(r.items))
      .catch(() => setItems([]))
  }, [projectKey])

  async function run(fn: () => Promise<unknown>) {
    setError(null)
    setSent(false)
    try {
      const r = (await fn()) as BudgetChange | object | null
      setSent(r !== null && 'requested_at' in r)
      setStamp((n) => n + 1)
      load()
      return true
    } catch (err) {
      setError(explainBudget(err))
      return false
    }
  }

  async function save(e: FormEvent) {
    e.preventDefault()
    const body = {
      work_item: form.work_item || null,
      category: form.category === 'labor' ? 'labor' : 'expense',
      travel_kind: form.category === 'labor' || form.category === 'expense' ? null : form.category,
      label: form.label || (form.category in TRAVEL_KIND ? TRAVEL_KIND[form.category as TravelKind] : ''),
      amount: Number(form.amount),
      hours: form.category === 'labor' && form.hours !== '' ? Number(form.hours) : null,
      currency: form.currency || b?.currency,
      note: form.note || null,
    }
    const ok = await run(() => (editing ? api('PATCH', `/budget-lines/${editing}`, body) : api('POST', `/projects/${projectKey}/budget-lines`, body)))
    if (ok) {
      setForm(emptyForm)
      setEditing(null)
    }
  }

  function edit(l: BudgetLine) {
    setEditing(l.id)
    setForm({
      work_item: l.work_item_id ?? '',
      category: l.travel_kind ?? l.category,
      label: l.label,
      amount: String(l.amount),
      hours: l.hours === null ? '' : String(l.hours),
      currency: l.currency,
      note: l.note ?? '',
    })
  }

  if (!b) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">{t('Yükleniyor…')}</p>
  const cur = b.currency
  const tot = b.total
  const exportSheets = () => [
    sheet<BudgetFigures & { wbs: string; title: string }>(t('Bütçe'), [
      { label: t('WBS'), width: 10, value: (r) => r.wbs },
      { label: t('İş'), width: 48, value: (r) => r.title },
      { label: t('Bütçe ({cur})', { cur }), kind: 'money', width: 18, value: (r) => r.budget },
      { label: t('Planlanan ({cur})', { cur }), kind: 'money', width: 18, value: (r) => r.planned_cost },
      { label: t('Gerçekleşen ({cur})', { cur }), kind: 'money', width: 18, value: (r) => r.actual_cost + r.actual_expense },
      { label: t('Kalan ({cur})', { cur }), kind: 'money', width: 18, value: (r) => r.remaining },
      { label: t('Bütçe (sa)'), kind: 'num', value: (r) => r.labor_budget_hours },
      { label: t('Planlanan (sa)'), kind: 'num', value: (r) => r.planned_hours },
      { label: t('Gerçekleşen (sa)'), kind: 'num', value: (r) => r.actual_hours },
      { label: t('Durum'), value: (r) => LEVEL[r.level] },
    ], [{ ...tot, wbs: '', title: t('Proje toplamı') }, ...b.items.map((r) => ({ ...r, title: `${r.key} ${r.title}` }))]),
    sheet(t('Bütçe kalemleri'), [
      { label: t('Kapsam'), width: 40, value: (l) => (l.work_item_id === null ? t('Proje') : l.work_item_key ? `${l.work_item_key} ${l.work_item_title}` : t('silinmiş iş')) },
      { label: t('Tür'), width: 24, value: (l) => typeOf(l) },
      { label: t('Kalem'), width: 32, value: (l) => l.label },
      { label: t('Tutar'), kind: 'money', value: (l) => l.amount },
      { label: t('Para birimi'), width: 12, value: (l) => l.currency },
      { label: t('Saat'), kind: 'num', value: (l) => l.hours },
      { label: t('Not'), width: 40, value: (l) => l.note },
    ], b.lines),
  ]

  return (
    <>
      <div className="tab-tools">
        <ExportButton name={`${projectKey}-${t('butce')}`} sheets={exportSheets} />
      </div>
      <div className="ev-tiles">
        <Tile k={t('Toplam bütçe')} v={money(tot.budget, cur)} s={t('işçilik {labor_budget} · dışı {expense_budget}', { labor_budget: money(tot.labor_budget, cur), expense_budget: money(tot.expense_budget, cur) })} />
        <Tile k={t('Planlanan işçilik')} v={money(tot.planned_cost, cur)} s={t('{planned_pct} · {planned_hours} sa', { planned_pct: pct(tot.planned_pct), planned_hours: num(tot.planned_hours) })} />
        <Tile k={t('Gerçekleşen (onaylı)')} v={money(tot.actual_cost + tot.actual_expense, cur)} s={t('{actual_pct} · {actual_hours} sa', { actual_pct: pct(tot.actual_pct), actual_hours: num(tot.actual_hours) })} />
        <Tile k={t('Kalan')} v={money(tot.remaining, cur)} s={t('plan sapması {plan_variance}', { plan_variance: money(tot.plan_variance, cur) })} />
        <div className="ev-tile">
          <div className="k">{t('Durum')}</div>
          <div className="v">
            <span className={`lvl ${tot.level}`}>{LEVEL[tot.level]}</span>
          </div>
          <div className="s">
            {t('uyarı {warn} · aşım {alert}', { warn: pct(b.warn_pct), alert: pct(b.alert_pct) })}
          </div>
        </div>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {sent && <p className="info" role="status">{t('Değişiklik onaya gönderildi. Onaylanana kadar bütçe değişmez.')}</p>}
      {[...(b.warnings ?? []), ...(tot.warnings ?? [])].map((w) => (
        <p key={w} className="muted">
          ⚠ {w}
        </p>
      ))}

      <h3>{t('Bütçe / plan / gerçekleşen')}</h3>
      <table className="grid">
        <thead>
          <tr>
            <th>{t('WBS')}</th>
            <th>{t('İş')}</th>
            <th>{t('Bütçe')}</th>
            <th>{t('Planlanan')}</th>
            <th>{t('Gerçekleşen')}</th>
            <th>{t('Kalan')}</th>
            <th>{t('Tüketim')}</th>
            <th>{t('Durum')}</th>
          </tr>
        </thead>
        <tbody>
          <Row wbs="" title={t('Proje toplamı')} f={tot} cur={cur} bold />
          {b.items.map((r) => (
            <Row key={r.id} wbs={r.wbs} title={`${r.key} ${r.title}`} f={r} cur={cur} />
          ))}
        </tbody>
      </table>
      {b.items.length === 0 && <p className="muted">{t('Faz bazında bütçe yok. Bir kalemi bir faza bağlarsanız burada ayrıca karşılaştırılır.')}</p>}

      {b.travel && (
        <>
          <h3>{t('Seyahat bütçesi')}</h3>
          <TravelTable s={b.travel} />
        </>
      )}

      <h3>{t('Bütçe kalemleri')}</h3>
      <table className="grid">
        <thead>
          <tr>
            <th>{t('Kapsam')}</th>
            <th>{t('Tür')}</th>
            <th>{t('Kalem')}</th>
            <th>{t('Tutar')}</th>
            <th>{t('Saat')}</th>
            <th>{t('Not')}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {b.lines.map((l) => (
            <tr key={l.id}>
              <td>{l.work_item_id === null ? t('Proje') : l.work_item_key ? `${l.work_item_key} ${l.work_item_title}` : t('silinmiş iş')}</td>
              <td>{typeOf(l)}</td>
              <td>{l.label}</td>
              <td>{money(l.amount, l.currency)}</td>
              <td>{num(l.hours)}</td>
              <td>{l.note}</td>
              <td>
                {canManage && (
                  <>
                    <button className="link" onClick={() => edit(l)}>
                      {t('Düzenle')}
                    </button>{' '}
                    <button className="link" onClick={() => void run(() => api('DELETE', `/budget-lines/${l.id}`))}>
                      {t('Sil')}
                    </button>
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {b.lines.length === 0 && <p className="muted">{t('Henüz bütçe kalemi yok.')}</p>}

      <PendingChanges key={stamp} projectKey={projectKey} onChanged={load} />

      {canManage && (
        <div className="panel">
          <h3>{editing ? t('Kalemi düzenle') : t('Kalem ekle')}</h3>
          <form className="inline-form" onSubmit={(e) => void save(e)}>
            <select aria-label={t('Kapsam')} value={form.work_item} onChange={(e) => setForm({ ...form, work_item: e.target.value })}>
              <option value="">{t('Proje geneli')}</option>
              {items.map((w) => (
                <option key={w.id} value={w.id}>
                  {w.wbs} {w.title}
                </option>
              ))}
            </select>
            <select aria-label={t('Tür')} value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value as LineForm['category'] })}>
              <option value="labor">{t('İşçilik')}</option>
              <option value="expense">{t('İşçilik dışı')}</option>
              <optgroup label={t('Seyahat')}>
                {TRAVEL_KINDS.map((k) => (
                  <option key={k} value={k}>
                    {TRAVEL_KIND[k]}
                  </option>
                ))}
              </optgroup>
            </select>
            <input aria-label={t('Kalem adı')} placeholder={t('Kalem (ör. Geliştirme, Lisans)')} value={form.label} onChange={(e) => setForm({ ...form, label: e.target.value })} required={!(form.category in TRAVEL_KIND)} />
            <NumberInput aria-label={t('Tutar')} placeholder={t('Tutar')} size={14} value={form.amount} onChange={(v) => setForm({ ...form, amount: v })} required />
            {form.category === 'labor' && <NumberInput aria-label={t('Saat')} placeholder={t('Saat')} size={8} value={form.hours} onChange={(v) => setForm({ ...form, hours: v })} />}
            <input aria-label={t('Para birimi')} placeholder={cur} size={4} maxLength={3} value={form.currency} onChange={(e) => setForm({ ...form, currency: e.target.value.toUpperCase() })} />
            <input aria-label={t('Not')} placeholder={t('Not')} value={form.note} onChange={(e) => setForm({ ...form, note: e.target.value })} />
            <button className="primary">{editing ? t('Kaydet') : t('Ekle')}</button>
            {editing && (
              <button
                type="button"
                onClick={() => {
                  setEditing(null)
                  setForm(emptyForm)
                }}
              >
                {t('Vazgeç')}
              </button>
            )}
          </form>
          <form
            className="inline-form"
            style={{ marginTop: 12 }}
            onSubmit={(e) => {
              e.preventDefault()
              void run(() => api('PATCH', `/projects/${projectKey}/budget`, { warn_pct: Number(limits.warn), alert_pct: Number(limits.alert) }))
            }}
          >
            <label className="muted">
              {t('Uyarı eşiği %')}{' '}<input type="number" min="1" max="1000" size={5} value={limits.warn} onChange={(e) => setLimits({ ...limits, warn: e.target.value })} />
            </label>
            <label className="muted">
              {t('Aşım eşiği %')}{' '}<input type="number" min="1" max="1000" size={5} value={limits.alert} onChange={(e) => setLimits({ ...limits, alert: e.target.value })} />
            </label>
            <button>{t('Eşikleri kaydet')}</button>
          </form>
        </div>
      )}
      <p className="muted">
        {t('Planlanan: atamalar × oran (Maliyet sekmesi). Gerçekleşen: onaylı zaman girişleri, girişteki maliyetle. İşçilik dışı gerçekleşen: Seyahat ve Hakediş sekmelerinde girilen giderler. Tutarlar {cur}; başka para birimindeki kalemler {as_of} kuruyla çevrilir.', { cur, as_of: dmy(b.as_of) })}
      </p>
    </>
  )
}

// Changes of this project still waiting; nothing at all when there are none.
function PendingChanges({ projectKey, onChanged }: { projectKey: string; onChanged: () => void }) {
  const [any, setAny] = useState(false)
  useEffect(() => {
    api<{ items: BudgetChange[] }>('GET', `/projects/${projectKey}/budget-changes`)
      .then((r) => setAny(r.items.some((c) => c.status === 'pending')))
      .catch(() => setAny(false))
  }, [projectKey])
  if (!any) return null
  return (
    <>
      <h3>{t('Onay bekleyen değişiklikler')}</h3>
      <BudgetChanges projectKey={projectKey} onlyPending onChanged={onChanged} />
    </>
  )
}

function Tile({ k, v, s }: { k: string; v: string; s: string }) {
  return (
    <div className="ev-tile">
      <div className="k">{k}</div>
      <div className="v">{v}</div>
      <div className="s">{s}</div>
    </div>
  )
}

function Row({ wbs, title, f, cur, bold }: { wbs: string; title: string; f: BudgetFigures; cur: string; bold?: boolean }) {
  const base = f.labor_budget > 0 ? f.labor_budget : f.budget
  const w = (v: number) => (base > 0 ? `${Math.min(100, (v / base) * 100)}%` : '0')
  return (
    <tr style={bold ? { fontWeight: 600 } : undefined} title={f.warnings?.join('; ')}>
      <td>{wbs}</td>
      <td>{title}</td>
      <td>
        {money(f.budget, cur)}
        {f.labor_budget_hours > 0 && <span className="muted">{' '}{t('· {labor_budget_hours} sa', { labor_budget_hours: num(f.labor_budget_hours) })}</span>}
      </td>
      <td>
        {money(f.planned_cost, cur)}
        <span className="muted">{' '}{t('· {planned_hours} sa', { planned_hours: num(f.planned_hours) })}</span>
      </td>
      <td>
        {money(f.actual_cost + f.actual_expense, cur)}
        <span className="muted">{' '}{t('· {actual_hours} sa', { actual_hours: num(f.actual_hours) })}</span>
      </td>
      <td>{money(f.remaining, cur)}</td>
      <td>
        <div className={`bbar${f.planned_cost > base ? ' over' : ''}`} aria-label={t('plan {planned_pct}, gerçekleşen {actual_pct}', { planned_pct: pct(f.planned_pct), actual_pct: pct(f.actual_pct) })}>
          <i className="plan" style={{ width: w(f.planned_cost) }} />
          <i className="act" style={{ width: w(f.actual_cost) }} />
        </div>
        <span className="muted">
          {t('plan {planned_pct} · gerç. {actual_pct}', { planned_pct: pct(f.planned_pct), actual_pct: pct(f.actual_pct) })}
        </span>
      </td>
      <td>
        <span className={`lvl ${f.level}`}>{LEVEL[f.level]}</span>
        {f.warnings?.length ? ' ⚠' : ''}
      </td>
    </tr>
  )
}
