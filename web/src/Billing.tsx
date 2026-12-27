import { useCallback, useEffect, useState, type FormEvent } from 'react'
import NumberInput from './NumberInput'
import BillingTemplates from './BillingTemplates'
import { placeText, useTemplates } from './templateLines'
import { api, ApiError, money, type Billing as Bill, type BillingFigures, type BillingKind, type Contract, type CostCategory, type ProjectBilling } from './api'
import { ColumnChart, Tiles, type Series, type Tile } from './charts'
import { t, num, dmy, pct as fmtPct, locale } from './i18n'
import ExportButton from './ExportButton'
import { sheet } from './xlsx'

const pct = (v: number) => fmtPct(num(v))
// whole amounts for tiles and tables: millions do not need cents
const amt = (v: number, cur: string) => `${v.toLocaleString(locale, { maximumFractionDigits: 0 })} ${cur}`
const compact = (v: number, cur: string) => `${v.toLocaleString(locale, { notation: 'compact', maximumFractionDigits: 1 })} ${cur}`

// Server warnings, worded in the reader's language.
function warning(w: string): string {
  let m = /^(\d+) approved time entries have no recorded cost$/.exec(w)
  if (m) return t('{n} onaylı zaman kaydının maliyeti yok (saatleri sayılır, maliyeti sayılmaz).', { n: m[1] })
  m = /^no exchange rate (\w+)->(\w+)/.exec(w)
  if (m) return t('{from}→{to} döviz kuru yok; bazı maliyetler hesaba katılmadı.', { from: m[1], to: m[2] })
  m = /^([\d.]+) logged hours on or before (\S+) are not approved yet$/.exec(w)
  if (m) return t('{date} dahil {h} saat zaman girişi henüz onaylanmadı; maliyete girmedi.', { h: num(Number(m[1])), date: dmy(m[2]) })
  return w
}

// Progress billing / hakediş (ADR 0045): the contract, the billing plan
// (advance / progress / final) and, at every billing date and today, planned
// vs actual: billed vs earned, man-days, cost vs plan, cost per man-day vs
// target, margin and forecast. Approving a billing (whoever the
// project's approval rule names, ADR 0055) freezes its
// figures and closes time and costs up to its date for good.

const KIND: Record<BillingKind, string> = { advance: t('Avans'), progress: t('Ara hakediş'), final: t('Final') }
const CATEGORY: Record<CostCategory, string> = { license: t('Lisans'), hardware: t('Donanım'), travel: t('Seyahat'), subcontract: t('Taşeron'), other: t('Diğer') }
const SERIES: Series[] = [
  { key: 'billed', label: t('Faturalanan (kümülatif)'), color: 'var(--series-1)' },
  { key: 'earned', label: t('Kazanılan (ilerleme)'), color: 'var(--series-3)' },
  { key: 'cost', label: t('Gerçekleşen maliyet'), color: 'var(--series-2)' },
]

function explain(err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'billing_order':
        return t('Önce daha erken tarihli hakedişleri onaylayın.')
      case 'billing_closed':
        return t('Bu tarih onaylanmış bir hakediş döneminde; zaman ve maliyet artık değiştirilemez.')
      case 'billing_approved':
        return t('Onaylanmış hakediş değiştirilemez.')
      case 'no_contract':
        return t('Önce sözleşme bilgilerini girin.')
    }
    if (err.field === 'percent') return err.message.includes('add up') ? t('Hakedişlerin toplamı sözleşmenin %100’ünü aşamaz.') : t('Oran 0’dan büyük ve en fazla 100 olmalı.')
    if (err.field === 'due_date') return err.message.includes('after the last') ? t('Tarih son onaylanan hakedişten sonra olmalı.') : err.message.includes('approved on or after') ? t('Hakediş tarihi gelmeden onaylanamaz.') : t('Geçerli bir tarih girin.')
    if (err.field === 'end_date') return t('Bitiş tarihi başlangıçtan önce olamaz.')
    if (err.field === 'currency') return t('Para birimi 3 harfli ISO kodu olmalı (ör. USD).')
    if (err.status === 403) return t('Bu işlem için yetkiniz yok.')
  }
  return err instanceof Error ? err.message : String(err)
}

export default function Billing({ projectKey, canTemplates = false, onApproved }: { projectKey: string; canTemplates?: boolean; onApproved?: () => void }) {
  const [data, setData] = useState<ProjectBilling | null>(null)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [editContract, setEditContract] = useState(false)
  const [force, setForce] = useState<Bill | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api<ProjectBilling>('GET', `/projects/${projectKey}/billing`)
      .then(setData)
      .catch((e: unknown) => setMsg({ ok: false, text: explain(e) }))
  }, [projectKey])
  useEffect(load, [load])

  async function run(fn: () => Promise<unknown>, ok?: string) {
    setMsg(null)
    setBusy(true)
    try {
      await fn()
      if (ok) setMsg({ ok: true, text: ok })
      load()
      return true
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
      return false
    } finally {
      setBusy(false)
    }
  }

  async function approve(b: Bill, forced: boolean) {
    setMsg(null)
    setBusy(true)
    try {
      await api('POST', `/billings/${b.id}/approve`, { force: forced })
      setForce(null)
      setMsg({ ok: true, text: t('{name} onaylandı. {date} dahil zaman ve maliyetler kapandı.', { name: b.name, date: dmy(b.due_date) }) })
      load()
      onApproved?.()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'billing_has_open_time') setForce(b)
      else setMsg({ ok: false, text: explain(err) })
    } finally {
      setBusy(false)
    }
  }

  if (!data) return msg ? <p className="error">{msg.text}</p> : <p className="muted">{t('Yükleniyor…')}</p>
  const c = data.contract
  const cur = c?.currency ?? ''

  return (
    <div className="billing viz">
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {(!c || editContract) && data.can_manage ? (
        <ContractForm projectKey={projectKey} contract={c} onDone={() => setEditContract(false)} run={run} />
      ) : c ? (
        <ContractView c={c} canEdit={data.can_manage} onEdit={() => setEditContract(true)} />
      ) : (
        <p className="muted">{t('Bu projenin sözleşmesi henüz girilmedi.')}</p>
      )}

      {c && data.today && <TodayTiles c={c} f={data.today} />}

      {c && (
        <>
          <section className="viz-section">
            <div className="tab-tools">
              <h3>{t('Hakediş planı')}</h3>
              <ExportButton name={`${projectKey}-${t('hakedis')}`} sheets={() => exportSheets(data, cur)} />
            </div>
            <p className="muted small">
              {t('Her hakediş sözleşme bedelinin bir oranıdır. Hakediş tarihinde planlanan ve gerçekleşen karşılaştırılır; onaylanan hakediş dondurulur ve o tarihe kadarki zaman ve maliyetler bir daha açılmaz.')}
              {data.billed_until && <> {t('Kapanan dönem: {date} dahil.', { date: dmy(data.billed_until) })}</>}
            </p>
            {force && (
              <div className="tp-confirm" role="alertdialog" aria-label={t('Hakediş onayı')}>
                <p>{t('{date} dahil onaylanmamış zaman kayıtları var. Onaylarsanız bu kayıtlar olduğu gibi kapanır ve maliyete girmez.', { date: dmy(force.due_date) })}</p>
                <div className="row-actions">
                  <button className="primary" disabled={busy} onClick={() => void approve(force, true)}>
                    {t('Yine de onayla')}
                  </button>
                  <button className="chip" onClick={() => setForce(null)}>
                    {t('Vazgeç')}
                  </button>
                </div>
              </div>
            )}
            <PlanTable data={data} cur={cur} busy={busy} onApprove={(b) => void approve(b, false)} onDelete={(b) => void run(() => api('DELETE', `/billings/${b.id}`))} />
            {data.can_manage && <PlanForm projectKey={projectKey} data={data} run={run} canTemplates={canTemplates} />}
          </section>

          {data.billings.length > 0 && <Chart data={data} cur={cur} />}

          <Costs projectKey={projectKey} data={data} cur={cur} run={run} />
        </>
      )}
      {c && data.today && data.today.warnings.length > 0 && (
        <ul className="muted small billing-warn">
          {data.today.warnings.map((w) => (
            <li key={w}>{warning(w)}</li>
          ))}
        </ul>
      )}
    </div>
  )
}

function ContractView({ c, canEdit, onEdit }: { c: Contract; canEdit: boolean; onEdit: () => void }) {
  const cur = c.currency
  return (
    <section className="billing-contract">
      <div className="billing-contract-head">
        <h3>{t('Sözleşme')}</h3>
        {canEdit && (
          <button className="chip" onClick={onEdit}>
            {t('Düzenle')}
          </button>
        )}
      </div>
      <dl className="billing-dl">
        <dt>{t('Sözleşme bedeli')}</dt>
        <dd>{amt(c.contract_value, cur)}</dd>
        <dt>{t('Adam-gün')}</dt>
        <dd>{c.man_days != null ? num(c.man_days) : '—'}</dd>
        <dt>{t('Hedef adam-gün maliyeti')}</dt>
        <dd>{c.target_day_rate != null ? amt(c.target_day_rate, cur) : '—'}</dd>
        <dt>{t('Planlanan işçilik maliyeti')}</dt>
        <dd>{c.planned_labor != null ? amt(c.planned_labor, cur) : '—'}</dd>
        <dt>{t('Diğer maliyetler (lisans vb.)')}</dt>
        <dd>{amt(c.other_costs, cur)}</dd>
        <dt>{t('Planlanan kâr')}</dt>
        <dd>
          {c.planned_margin != null ? amt(c.planned_margin, cur) : '—'}
          {c.planned_margin_pct != null && <span className="muted"> ({pct(c.planned_margin_pct)})</span>}
        </dd>
        <dt>{t('Sözleşme dönemi')}</dt>
        <dd>{c.start_date && c.end_date ? `${dmy(c.start_date)} – ${dmy(c.end_date)}` : '—'}</dd>
        <dt>{t('Adam-gün saati')}</dt>
        <dd>{num(c.hours_per_day)}</dd>
      </dl>
    </section>
  )
}

type Run = (fn: () => Promise<unknown>, ok?: string) => Promise<boolean>

function ContractForm({ projectKey, contract, onDone, run }: { projectKey: string; contract: Contract | null; onDone: () => void; run: Run }) {
  const s = (v: number | null | undefined) => (v === null || v === undefined ? '' : String(v))
  const [f, setF] = useState({
    contract_value: s(contract?.contract_value),
    currency: contract?.currency ?? '',
    man_days: s(contract?.man_days),
    target_day_rate: s(contract?.target_day_rate),
    other_costs: s(contract?.other_costs),
    hours_per_day: s(contract?.hours_per_day ?? 8),
    start_date: contract?.start_date ?? '',
    end_date: contract?.end_date ?? '',
  })
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v })
  const n = (v: string) => (v === '' ? null : Number(v))
  async function save(e: FormEvent) {
    e.preventDefault()
    const ok = await run(
      () =>
        api('PUT', `/projects/${projectKey}/contract`, {
          contract_value: n(f.contract_value),
          currency: f.currency,
          man_days: n(f.man_days),
          target_day_rate: n(f.target_day_rate),
          other_costs: n(f.other_costs) ?? 0,
          hours_per_day: n(f.hours_per_day) ?? 8,
          start_date: f.start_date || null,
          end_date: f.end_date || null,
        }),
      t('Sözleşme kaydedildi.'),
    )
    if (ok) onDone()
  }
  return (
    <form className="billing-contract billing-form" onSubmit={save}>
      <h3>{t('Sözleşme')}</h3>
      <label>
        {t('Sözleşme bedeli')}
        <NumberInput value={f.contract_value} onChange={set('contract_value')} required />
      </label>
      <label>
        {t('Para birimi')}
        <input value={f.currency} onChange={(e) => set('currency')(e.target.value.toUpperCase())} maxLength={3} placeholder={t('Proje para birimi')} />
      </label>
      <label>
        {t('Adam-gün')}
        <NumberInput value={f.man_days} onChange={set('man_days')} />
      </label>
      <label>
        {t('Hedef adam-gün maliyeti')}
        <NumberInput value={f.target_day_rate} onChange={set('target_day_rate')} />
      </label>
      <label>
        {t('Diğer maliyetler (lisans vb.)')}
        <NumberInput value={f.other_costs} onChange={set('other_costs')} />
      </label>
      <label>
        {t('Adam-gün saati')}
        <NumberInput value={f.hours_per_day} onChange={set('hours_per_day')} />
      </label>
      <label>
        {t('Başlangıç')}
        <input type="date" value={f.start_date} onChange={(e) => set('start_date')(e.target.value)} />
      </label>
      <label>
        {t('Bitiş')}
        <input type="date" value={f.end_date} onChange={(e) => set('end_date')(e.target.value)} />
      </label>
      <div className="row-actions">
        <button className="primary">{t('Kaydet')}</button>
        {contract && (
          <button type="button" className="chip" onClick={onDone}>
            {t('Vazgeç')}
          </button>
        )}
      </div>
      <p className="muted small">{t('Örnek: 10.000.000 USD bedel, 20.000 adam-gün, 400 USD hedef adam-gün maliyeti ve lisans gibi diğer maliyetler. Sözleşme dönemi, bugüne kadar planlanan adam-günü (doğrusal) hesaplamak için kullanılır.')}</p>
    </form>
  )
}

function TodayTiles({ c, f }: { c: Contract; f: BillingFigures }) {
  const cur = c.currency
  const tone = (v: number | null | undefined, good: boolean): Tile['tone'] => (v === null || v === undefined ? undefined : good ? 'green' : 'red')
  const items: Tile[] = [
    { k: t('Tamamlanma'), v: f.complete_pct != null ? pct(f.complete_pct) : '—', s: f.planned_man_days != null && c.man_days ? t('plan: {p}', { p: pct(Math.round((f.planned_man_days / c.man_days) * 1000) / 10) }) : undefined },
    { k: t('Faturalanan'), v: amt(f.billed, cur), s: pct(f.billed_pct) },
    { k: t('Kazanılan'), v: f.earned != null ? amt(f.earned, cur) : '—', s: f.over_billed != null ? (f.over_billed >= 0 ? t('{v} ilerlemenin önünde faturalandı', { v: amt(f.over_billed, cur) }) : t('{v} faturalanmayı bekliyor', { v: amt(-f.over_billed, cur) })) : undefined },
    { k: t('Gerçekleşen maliyet'), v: amt(f.cost, cur), s: f.planned_cost != null ? t('plan: {v}', { v: amt(f.planned_cost, cur) }) : undefined, tone: f.cost_variance != null ? tone(f.cost_variance, f.cost_variance >= 0) : undefined },
    { k: t('Adam-gün'), v: num(f.actual_man_days), s: f.planned_man_days != null ? t('plan: {v}', { v: num(f.planned_man_days) }) : undefined },
    { k: t('Ort. adam-gün maliyeti'), v: f.avg_day_rate != null ? amt(f.avg_day_rate, cur) : '—', s: c.target_day_rate != null ? t('hedef: {v}', { v: amt(c.target_day_rate, cur) }) : undefined, tone: f.avg_day_rate != null && c.target_day_rate != null ? tone(f.avg_day_rate, f.avg_day_rate <= c.target_day_rate) : undefined },
    { k: t('Bugünkü marj'), v: amt(f.margin, cur), s: t('faturalanan − maliyet'), tone: tone(f.margin, f.margin >= 0) },
    { k: t('Tahmini kâr'), v: f.forecast_margin != null ? amt(f.forecast_margin, cur) : '—', s: c.planned_margin != null ? t('plan: {v}', { v: amt(c.planned_margin, cur) }) : undefined, tone: f.forecast_margin != null && c.planned_margin != null ? tone(f.forecast_margin, f.forecast_margin >= c.planned_margin) : undefined },
  ]
  return (
    <section className="viz-section">
      <h3>{t('Bugün ({date})', { date: dmy(f.cutoff) })}</h3>
      <Tiles items={items} />
    </section>
  )
}

// The billing plan with its figures, and the other actual costs.
const exportSheets = (data: ProjectBilling, cur: string) => {
  // A future billing has no actuals yet, like in PlanTable.
  const today = data.today?.cutoff ?? ''
  const actual = (b: Bill) => (b.due_date <= today ? b.figures : null)
  return [
    sheet<Bill>(t('Hakediş planı'), [
      { label: t('Hakediş'), width: 28, value: (b) => b.name },
      { label: t('Tür'), value: (b) => KIND[b.kind] },
      { label: t('Tarih'), kind: 'date', value: (b) => b.due_date },
      { label: t('Kilometre taşı'), width: 22, value: (b) => b.milestone },
      { label: t('Oran (%)'), kind: 'num', value: (b) => b.percent },
      { label: t('Tutar ({cur})', { cur }), kind: 'money', width: 18, value: (b) => b.amount },
      { label: t('Faturalanan (küm.)'), kind: 'money', width: 20, value: (b) => b.figures?.billed },
      { label: t('Tamamlanma (%)'), kind: 'num', value: (b) => actual(b)?.complete_pct },
      { label: t('Kazanılan'), kind: 'money', value: (b) => actual(b)?.earned },
      { label: t('Planlanan adam-gün'), kind: 'num', width: 20, value: (b) => b.figures?.planned_man_days },
      { label: t('Gerçekleşen adam-gün'), kind: 'num', width: 20, value: (b) => actual(b)?.actual_man_days },
      { label: t('Planlanan maliyet'), kind: 'money', width: 18, value: (b) => b.figures?.planned_cost },
      { label: t('Gerçekleşen maliyet'), kind: 'money', width: 20, value: (b) => actual(b)?.cost },
      { label: t('Ort. adam-gün'), kind: 'money', value: (b) => actual(b)?.avg_day_rate },
      { label: t('Marj'), kind: 'money', value: (b) => actual(b)?.margin },
      { label: t('Durum'), value: (b) => (b.status === 'approved' ? t('Onaylandı') : b.due_date <= today ? t('Onay bekliyor') : t('Planlandı')) },
    ], data.billings),
    sheet(t('Diğer maliyetler'), [
      { label: t('Tarih'), kind: 'date', value: (c) => c.date },
      { label: t('Tür'), value: (c) => CATEGORY[c.category] },
      { label: t('Açıklama'), width: 40, value: (c) => c.description },
      { label: t('Tutar'), kind: 'money', value: (c) => c.amount },
      { label: t('Para birimi'), width: 12, value: (c) => c.currency },
    ], data.costs),
  ]
}

function PlanTable({ data, cur, busy, onApprove, onDelete }: { data: ProjectBilling; cur: string; busy: boolean; onApprove: (b: Bill) => void; onDelete: (b: Bill) => void }) {
  if (data.billings.length === 0) return <p className="muted">{t('Henüz hakediş planlanmadı.')}</p>
  const today = data.today?.cutoff ?? ''
  const firstOpen = data.billings.find((b) => b.status === 'planned')
  return (
    <div className="ts-scroll">
      <table className="grid billing-grid">
        <thead>
          <tr>
            <th>{t('Hakediş')}</th>
            <th>{t('Tarih')}</th>
            <th className="num">{t('Oran')}</th>
            <th className="num">{t('Tutar')}</th>
            <th className="num">{t('Faturalanan (küm.)')}</th>
            <th className="num">{t('Tamamlanma')}</th>
            <th className="num">{t('Kazanılan')}</th>
            <th className="num">{t('Adam-gün gerç. / plan')}</th>
            <th className="num">{t('Maliyet gerç. / plan')}</th>
            <th className="num">{t('Ort. adam-gün')}</th>
            <th className="num">{t('Marj')}</th>
            <th>{t('Durum')}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {data.billings.map((b) => {
            const f = b.figures
            const ended = b.due_date <= today
            // A future billing has no actuals yet: show its plan only.
            const a = ended ? f : null
            return (
              <tr key={b.id} className={b.status === 'approved' ? 'billing-approved' : undefined}>
                <td>
                  <strong>{b.name}</strong>
                  <div className="muted small">{KIND[b.kind]}</div>
                  {b.milestone && <div className="muted small">◆ {b.milestone}</div>}
                </td>
                <td>{dmy(b.due_date)}</td>
                <td className="num">{pct(b.percent)}</td>
                <td className="num">{amt(b.amount, cur)}</td>
                <td className="num">{f ? amt(f.billed, cur) : ''}</td>
                <td className="num">{a?.complete_pct != null ? pct(a.complete_pct) : '—'}</td>
                <td className="num">{a?.earned != null ? amt(a.earned, cur) : '—'}</td>
                <td className="num">
                  {a ? num(a.actual_man_days) : '—'} / {f?.planned_man_days != null ? num(f.planned_man_days) : '—'}
                </td>
                <td className={a && a.cost_variance != null && a.cost_variance < 0 ? 'num billing-bad' : 'num'}>
                  {a ? amt(a.cost, cur) : '—'} / {f?.planned_cost != null ? amt(f.planned_cost, cur) : '—'}
                </td>
                <td className="num">{a?.avg_day_rate != null ? amt(a.avg_day_rate, cur) : '—'}</td>
                <td className={a && a.margin < 0 ? 'num billing-bad' : 'num'}>{a ? amt(a.margin, cur) : '—'}</td>
                <td>
                  {b.status === 'approved' ? (
                    <span title={b.approved_at ? new Date(b.approved_at).toLocaleString() : ''}>
                      🔒 {t('Onaylandı')} <span className="muted small">{b.approved_by}</span>
                    </span>
                  ) : ended ? (
                    <span className="tp-warn">{t('Onay bekliyor')}</span>
                  ) : (
                    <span className="muted">{t('Planlandı')}</span>
                  )}
                </td>
                <td className="tp-action">
                  {b.status === 'planned' && data.can_approve && ended && b.id === firstOpen?.id && (
                    <button className="chip" disabled={busy} onClick={() => onApprove(b)}>
                      {t('Onayla')}
                    </button>
                  )}
                  {b.status === 'planned' && data.can_manage && (
                    <button className="chip" disabled={busy} aria-label={t('{name} sil', { name: b.name })} onClick={() => onDelete(b)}>
                      ✕
                    </button>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
        <tfoot>
          <tr>
            <th colSpan={2}>{t('Toplam')}</th>
            <th className={data.percent_sum > 100 ? 'num billing-bad' : 'num'}>{pct(data.percent_sum)}</th>
            <th className="num">{amt(data.billings.reduce((s, b) => s + b.amount, 0), cur)}</th>
            <th colSpan={9} />
          </tr>
        </tfoot>
      </table>
    </div>
  )
}

function PlanForm({ projectKey, data, run, canTemplates }: { projectKey: string; data: ProjectBilling; run: Run; canTemplates: boolean }) {
  const [f, setF] = useState({ name: '', kind: 'progress' as BillingKind, percent: '', due_date: '', milestone: '' })
  const [templates, reloadTemplates] = useTemplates()
  const [tpl, setTpl] = useState('')
  const [replace, setReplace] = useState(false)
  const [manage, setManage] = useState(false)
  async function add(e: FormEvent) {
    e.preventDefault()
    const ok = await run(() => api('POST', `/projects/${projectKey}/billings`, { name: f.name, kind: f.kind, percent: Number(f.percent), due_date: f.due_date, milestone: f.milestone || null }))
    if (ok) setF({ name: '', kind: 'progress', percent: '', due_date: '', milestone: '' })
  }
  // Templates (ADR 0048): plan every line of one, dated on the contract period.
  const chosen = templates.find((x) => x.id === tpl) ?? templates[0]
  const planned = data.billings.filter((b) => b.status === 'planned').length
  async function apply() {
    if (!chosen) return
    const ok = await run(
      () => api('POST', `/projects/${projectKey}/billing-templates/${chosen.id}/apply`, { replace: replace && planned > 0 }),
      t('"{name}" şablonu uygulandı: {n} hakediş planlandı. Oranları ve tarihleri düzenleyebilirsiniz.', { name: chosen.name, n: chosen.lines.length }),
    )
    if (ok) setReplace(false)
  }
  return (
    <>
      <form className="inline-form billing-plan-form" onSubmit={add}>
        <input aria-label={t('Hakediş adı')} placeholder={t('Hakediş adı')} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required maxLength={200} />
        <select aria-label={t('Tür')} value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value as BillingKind })}>
          {(Object.keys(KIND) as BillingKind[]).map((k) => (
            <option key={k} value={k}>
              {KIND[k]}
            </option>
          ))}
        </select>
        <NumberInput aria-label={t('Oran (%)')} placeholder={t('Oran (%)')} value={f.percent} onChange={(v) => setF({ ...f, percent: v })} required className="billing-pct" />
        <input type="date" aria-label={t('Hakediş tarihi')} value={f.due_date} onChange={(e) => setF({ ...f, due_date: e.target.value })} required />
        <input aria-label={t('Kilometre taşı (isteğe bağlı)')} placeholder={t('Kilometre taşı anahtarı (ör. ERP-12)')} value={f.milestone} onChange={(e) => setF({ ...f, milestone: e.target.value })} />
        <button className="primary">{t('Ekle')}</button>
      </form>
      <div className="bt-apply">
        <b>{t('Şablondan planla')}</b>
        {templates.length === 0 ? (
          <span className="muted small">{t('Tanımlı şablon yok.')}</span>
        ) : (
          <>
            <select aria-label={t('Hakediş şablonu')} value={chosen?.id ?? ''} onChange={(e) => setTpl(e.target.value)}>
              {templates.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </select>
            {planned > 0 && (
              <label className="check">
                <input type="checkbox" checked={replace} onChange={(e) => setReplace(e.target.checked)} />
                {t('Planlı {n} hakedişi sil ve yerine koy', { n: planned })}
              </label>
            )}
            <button type="button" className="primary" onClick={() => void apply()}>
              {t('Uygula')}
            </button>
          </>
        )}
        {canTemplates && (
          <button type="button" className="link" aria-expanded={manage} onClick={() => setManage(!manage)}>
            {manage ? t('Şablon yönetimini kapat') : t('Şablonları yönet')}
          </button>
        )}
        {chosen && (
          <ol className="bt-lines bt-preview">
            {chosen.lines.map((l, i) => (
              <li key={i}>
                {l.name} · <b>{pct(l.percent)}</b> · <span className="muted">{placeText(l)}</span>
              </li>
            ))}
          </ol>
        )}
        {!data.contract?.start_date && <p className="muted small">{t('Sözleşmede başlangıç/bitiş tarihi yoksa tarihler bugüne göre verilir.')}</p>}
      </div>
      {manage && <BillingTemplates canManage onChanged={reloadTemplates} />}
    </>
  )
}

function Chart({ data, cur }: { data: ProjectBilling; cur: string }) {
  const today = data.today?.cutoff ?? ''
  const rows = data.billings.filter((b) => b.figures && b.due_date <= today).map((b) => ({ label: b.name, f: b.figures as BillingFigures }))
  if (data.today) rows.push({ label: t('Bugün'), f: data.today })
  rows.sort((a, b) => a.f.cutoff.localeCompare(b.f.cutoff))
  return (
    <section className="viz-section viz-card">
      <h3>{t('Faturalanan, kazanılan ve maliyet (hakediş tarihlerinde)')}</h3>
      <p className="muted small">{t('Geçmiş hakediş tarihleri ve bugün. Faturalanan kazanılanın üstündeyse ilerlemenin önünde faturalanmış demektir; maliyet faturalananın altında kalmalı.')}</p>
      <ColumnChart
        label={t('Hakediş tarihlerinde faturalanan, kazanılan ve gerçekleşen maliyet')}
        categories={rows.map((r) => `${r.label} · ${dmy(r.f.cutoff)}`)}
        series={SERIES}
        values={[rows.map((r) => r.f.billed), rows.map((r) => r.f.earned ?? 0), rows.map((r) => r.f.cost)]}
        format={(v) => compact(v, cur)}
      />
    </section>
  )
}

function Costs({ projectKey, data, cur, run }: { projectKey: string; data: ProjectBilling; cur: string; run: Run }) {
  const [f, setF] = useState(() => ({ date: new Date().toISOString().slice(0, 10), category: 'license' as CostCategory, description: '', amount: '', currency: '' }))
  async function add(e: FormEvent) {
    e.preventDefault()
    const ok = await run(() => api('POST', `/projects/${projectKey}/cost-entries`, { ...f, amount: Number(f.amount), currency: f.currency || cur }))
    if (ok) setF({ ...f, description: '', amount: '' })
  }
  const total = data.costs.filter((c) => c.currency === cur).reduce((s, c) => s + c.amount, 0)
  return (
    <section className="viz-section">
      <h3>{t('Diğer gerçekleşen maliyetler')}</h3>
      <p className="muted small">{t('Lisans, donanım, seyahat, taşeron gibi işçilik dışı harcamalar. Hakediş karşılaştırmasında maliyete eklenir.')}</p>
      {data.costs.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Tarih')}</th>
              <th>{t('Tür')}</th>
              <th>{t('Açıklama')}</th>
              <th className="num">{t('Tutar')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {data.costs.map((x) => (
              <tr key={x.id}>
                <td>{dmy(x.date)}</td>
                <td>{CATEGORY[x.category]}</td>
                <td>{x.description}</td>
                <td className="num">{money(x.amount, x.currency)}</td>
                <td className="tp-action">
                  {x.locked ? (
                    <span className="muted" title={t('Onaylanmış hakediş döneminde')}>
                      🔒
                    </span>
                  ) : (
                    data.can_manage && (
                      <button className="chip" aria-label={t('{name} sil', { name: x.description })} onClick={() => void run(() => api('DELETE', `/cost-entries/${x.id}`))}>
                        ✕
                      </button>
                    )
                  )}
                </td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr>
              <th colSpan={3}>{t('Toplam ({cur})', { cur })}</th>
              <th className="num">{money(total, cur)}</th>
              <th />
            </tr>
          </tfoot>
        </table>
      )}
      {data.can_manage && (
        <form className="inline-form" onSubmit={add}>
          <input type="date" aria-label={t('Tarih')} value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} required />
          <select aria-label={t('Tür')} value={f.category} onChange={(e) => setF({ ...f, category: e.target.value as CostCategory })}>
            {(Object.keys(CATEGORY) as CostCategory[]).map((k) => (
              <option key={k} value={k}>
                {CATEGORY[k]}
              </option>
            ))}
          </select>
          <input aria-label={t('Açıklama')} placeholder={t('Açıklama')} value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} required maxLength={500} />
          <NumberInput aria-label={t('Tutar')} placeholder={t('Tutar')} value={f.amount} onChange={(v) => setF({ ...f, amount: v })} required />
          <input aria-label={t('Para birimi')} placeholder={cur} value={f.currency} onChange={(e) => setF({ ...f, currency: e.target.value.toUpperCase() })} maxLength={3} size={4} />
          <button className="primary">{t('Ekle')}</button>
        </form>
      )}
    </section>
  )
}
