import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, money, type BudgetFigures, type BudgetLevel, type BudgetLine, type ProjectBudget, type WorkItem } from './api'

const LEVEL: Record<BudgetLevel, string> = { none: 'bütçe yok', green: 'yolunda', amber: 'uyarı', red: 'aşım' }
const CATEGORY = { labor: 'İşçilik', expense: 'İşçilik dışı' }
const pct = (v: number | null) => (v === null ? '—' : `%${v.toLocaleString('tr-TR')}`)

type LineForm = { work_item: string; category: 'labor' | 'expense'; label: string; amount: string; hours: string; currency: string; note: string }
const emptyForm: LineForm = { work_item: '', category: 'labor', label: '', amount: '', hours: '', currency: '', note: '' }

// Project and phase budget (FR-602) against planned cost and approved time
// (FR-604). Managers edit lines and thresholds; everyone in the project reads.
export default function Budget({ projectKey, canManage }: { projectKey: string; canManage: boolean }) {
  const [b, setB] = useState<ProjectBudget | null>(null)
  const [items, setItems] = useState<WorkItem[]>([])
  const [form, setForm] = useState<LineForm>(emptyForm)
  const [editing, setEditing] = useState<string | null>(null)
  const [limits, setLimits] = useState({ warn: '', alert: '' })
  const [error, setError] = useState<string | null>(null)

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
    try {
      await fn()
      load()
      return true
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      return false
    }
  }

  async function save(e: FormEvent) {
    e.preventDefault()
    const body = {
      work_item: form.work_item || null,
      category: form.category,
      label: form.label,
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
      category: l.category,
      label: l.label,
      amount: String(l.amount),
      hours: l.hours === null ? '' : String(l.hours),
      currency: l.currency,
      note: l.note ?? '',
    })
  }

  if (!b) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">Yükleniyor…</p>
  const cur = b.currency
  const t = b.total

  return (
    <>
      <div className="ev-tiles">
        <Tile k="Toplam bütçe" v={money(t.budget, cur)} s={`işçilik ${money(t.labor_budget, cur)} · dışı ${money(t.expense_budget, cur)}`} />
        <Tile k="Planlanan işçilik" v={money(t.planned_cost, cur)} s={`${pct(t.planned_pct)} · ${t.planned_hours} sa`} />
        <Tile k="Gerçekleşen (onaylı)" v={money(t.actual_cost + t.actual_expense, cur)} s={`${pct(t.actual_pct)} · ${t.actual_hours} sa`} />
        <Tile k="Kalan" v={money(t.remaining, cur)} s={`plan sapması ${money(t.plan_variance, cur)}`} />
        <div className="ev-tile">
          <div className="k">Durum</div>
          <div className="v">
            <span className={`lvl ${t.level}`}>{LEVEL[t.level]}</span>
          </div>
          <div className="s">
            uyarı %{b.warn_pct} · aşım %{b.alert_pct}
          </div>
        </div>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {[...(b.warnings ?? []), ...(t.warnings ?? [])].map((w) => (
        <p key={w} className="muted">
          ⚠ {w}
        </p>
      ))}

      <h3>Bütçe / plan / gerçekleşen</h3>
      <table className="grid">
        <thead>
          <tr>
            <th>WBS</th>
            <th>İş</th>
            <th>Bütçe</th>
            <th>Planlanan</th>
            <th>Gerçekleşen</th>
            <th>Kalan</th>
            <th>Tüketim</th>
            <th>Durum</th>
          </tr>
        </thead>
        <tbody>
          <Row wbs="" title="Proje toplamı" f={t} cur={cur} bold />
          {b.items.map((r) => (
            <Row key={r.id} wbs={r.wbs} title={`${r.key} ${r.title}`} f={r} cur={cur} />
          ))}
        </tbody>
      </table>
      {b.items.length === 0 && <p className="muted">Faz bazında bütçe yok. Bir kalemi bir faza bağlarsanız burada ayrıca karşılaştırılır.</p>}

      <h3>Bütçe kalemleri</h3>
      <table className="grid">
        <thead>
          <tr>
            <th>Kapsam</th>
            <th>Tür</th>
            <th>Kalem</th>
            <th>Tutar</th>
            <th>Saat</th>
            <th>Not</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {b.lines.map((l) => (
            <tr key={l.id}>
              <td>{l.work_item_id === null ? 'Proje' : l.work_item_key ? `${l.work_item_key} ${l.work_item_title}` : 'silinmiş iş'}</td>
              <td>{CATEGORY[l.category]}</td>
              <td>{l.label}</td>
              <td>{money(l.amount, l.currency)}</td>
              <td>{l.hours ?? ''}</td>
              <td>{l.note}</td>
              <td>
                {canManage && (
                  <>
                    <button className="link" onClick={() => edit(l)}>
                      Düzenle
                    </button>{' '}
                    <button className="link" onClick={() => void run(() => api('DELETE', `/budget-lines/${l.id}`))}>
                      Sil
                    </button>
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {b.lines.length === 0 && <p className="muted">Henüz bütçe kalemi yok.</p>}

      {canManage && (
        <div className="panel">
          <h3>{editing ? 'Kalemi düzenle' : 'Kalem ekle'}</h3>
          <form className="inline-form" onSubmit={(e) => void save(e)}>
            <select aria-label="Kapsam" value={form.work_item} onChange={(e) => setForm({ ...form, work_item: e.target.value })}>
              <option value="">Proje geneli</option>
              {items.map((w) => (
                <option key={w.id} value={w.id}>
                  {w.wbs} {w.title}
                </option>
              ))}
            </select>
            <select aria-label="Tür" value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value as LineForm['category'] })}>
              <option value="labor">İşçilik</option>
              <option value="expense">İşçilik dışı</option>
            </select>
            <input aria-label="Kalem adı" placeholder="Kalem (ör. Geliştirme, Lisans)" value={form.label} onChange={(e) => setForm({ ...form, label: e.target.value })} required />
            <input aria-label="Tutar" type="number" min="0" step="0.01" placeholder="Tutar" size={10} value={form.amount} onChange={(e) => setForm({ ...form, amount: e.target.value })} required />
            {form.category === 'labor' && <input aria-label="Saat" type="number" min="0" step="0.5" placeholder="Saat" size={6} value={form.hours} onChange={(e) => setForm({ ...form, hours: e.target.value })} />}
            <input aria-label="Para birimi" placeholder={cur} size={4} maxLength={3} value={form.currency} onChange={(e) => setForm({ ...form, currency: e.target.value.toUpperCase() })} />
            <input aria-label="Not" placeholder="Not" value={form.note} onChange={(e) => setForm({ ...form, note: e.target.value })} />
            <button className="primary">{editing ? 'Kaydet' : 'Ekle'}</button>
            {editing && (
              <button
                type="button"
                onClick={() => {
                  setEditing(null)
                  setForm(emptyForm)
                }}
              >
                Vazgeç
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
              Uyarı eşiği % <input type="number" min="1" max="1000" size={5} value={limits.warn} onChange={(e) => setLimits({ ...limits, warn: e.target.value })} />
            </label>
            <label className="muted">
              Aşım eşiği % <input type="number" min="1" max="1000" size={5} value={limits.alert} onChange={(e) => setLimits({ ...limits, alert: e.target.value })} />
            </label>
            <button>Eşikleri kaydet</button>
          </form>
        </div>
      )}
      <p className="muted">
        Planlanan: atamalar × oran (Maliyet sekmesi). Gerçekleşen: onaylı zaman girişleri, girişteki maliyetle. İşçilik dışı gerçekleşen gider girişi (FR-605) henüz yok. Tutarlar {cur}; başka para birimindeki kalemler {b.as_of} kuruyla çevrilir.
      </p>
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
        {f.labor_budget_hours > 0 && <span className="muted"> · {f.labor_budget_hours} sa</span>}
      </td>
      <td>
        {money(f.planned_cost, cur)}
        <span className="muted"> · {f.planned_hours} sa</span>
      </td>
      <td>
        {money(f.actual_cost + f.actual_expense, cur)}
        <span className="muted"> · {f.actual_hours} sa</span>
      </td>
      <td>{money(f.remaining, cur)}</td>
      <td>
        <div className={`bbar${f.planned_cost > base ? ' over' : ''}`} aria-label={`plan ${pct(f.planned_pct)}, gerçekleşen ${pct(f.actual_pct)}`}>
          <i className="plan" style={{ width: w(f.planned_cost) }} />
          <i className="act" style={{ width: w(f.actual_cost) }} />
        </div>
        <span className="muted">
          plan {pct(f.planned_pct)} · gerç. {pct(f.actual_pct)}
        </span>
      </td>
      <td>
        <span className={`lvl ${f.level}`}>{LEVEL[f.level]}</span>
        {f.warnings?.length ? ' ⚠' : ''}
      </td>
    </tr>
  )
}
