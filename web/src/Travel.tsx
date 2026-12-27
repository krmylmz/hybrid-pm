import { useCallback, useEffect, useState, type FormEvent } from 'react'
import ExportButton from './ExportButton'
import NumberInput from './NumberInput'
import { api, money, type PerDiemRate, type ProjectMember, type ProjectTravel, type TravelKind, type Trip, type TripCost, type TripTraveller, type WorkItem } from './api'
import { Tiles } from './charts'
import { t, dmy, num } from './i18n'
import { budgetSheet, tripRows, tripSheet } from './travelSheets'
import { TravelTable } from './TravelTable'
import { COUNTRIES, DOC_STATUS, DOC_TONE, TRAVEL_KIND, TRAVEL_KINDS, TRAVEL_UNIT, TRIP_STATUS, TRIP_TONE, countryName, dayCount, defaultQuantity, tripError } from './travelText'

// "Seyahat" project tab (ADR 0052): the travel budget with what is left of
// it, and the project's trips. Managers plan, send, activate and enter the
// actual costs; the traveller answers in İşlerim > Seyahatlerim.

// One estimate row per heading; an empty amount is left out, an empty
// quantity follows the dates. table: the per diem of the country applies,
// where there is one, instead of a typed amount.
type CostRow = { kind: TravelKind; quantity: string; amount: string; currency: string; table: boolean }
type Rate = { amount: number; currency: string } | undefined

const emptyRows = (): CostRow[] => TRAVEL_KINDS.map((kind) => ({ kind, quantity: '', amount: '', currency: '', table: kind === 'per_diem' }))
const rateOf = (rates: PerDiemRate[], country: string): Rate => rates.find((r) => r.country === country)

function rowsOf(costs: TripCost[]): CostRow[] {
  const have = costs.map((c) => ({ kind: c.kind, quantity: String(c.quantity), amount: String(c.unit_amount), currency: c.currency, table: c.from_table }))
  return TRAVEL_KINDS.flatMap((k) => {
    const mine = have.filter((r) => r.kind === k)
    return mine.length > 0 ? mine : [{ kind: k, quantity: '', amount: '', currency: '', table: false }]
  })
}

function costsOf(rows: CostRow[], from: string, to: string, currency: string, rate: Rate): TripCost[] {
  return rows
    .map((r) => (r.table && rate ? { ...r, amount: String(rate.amount), currency: rate.currency } : { ...r, table: false }))
    .filter((r) => r.amount !== '')
    .map((r) => ({ from_table: r.table, kind: r.kind, quantity: r.quantity === '' ? defaultQuantity(r.kind, from, to) : Number(r.quantity), unit_amount: Number(r.amount), currency: r.currency || currency }))
}

function CostRows({ rows, onChange, from, to, currency, rate }: { rows: CostRow[]; onChange: (rows: CostRow[]) => void; from: string; to: string; currency: string; rate: Rate }) {
  const set = (i: number, patch: Partial<CostRow>) => onChange(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  return (
    <div className="table-scroll">
      <table className="grid trip-cost-form">
        <thead>
          <tr>
            <th>{t('Gider')}</th>
            <th>{t('Miktar')}</th>
            <th>{t('Birim tutar')}</th>
            <th>{t('Para birimi')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => {
            const table = r.table ? rate : undefined
            return (
              <tr key={i}>
                <td>
                  {TRAVEL_KIND[r.kind]}
                  {r.kind === 'per_diem' && rate && (
                    <label className="trip-check small">
                      <input type="checkbox" checked={r.table} onChange={(e) => set(i, { table: e.target.checked, amount: '', currency: '' })} /> {t('Tablodan')}
                    </label>
                  )}
                </td>
                <td>
                  <NumberInput aria-label={t('{kind}: miktar', { kind: TRAVEL_KIND[r.kind] })} size={5} placeholder={num(defaultQuantity(r.kind, from, to))} value={r.quantity} onChange={(v) => set(i, { quantity: v })} />{' '}
                  <span className="muted small">{TRAVEL_UNIT[r.kind]}</span>
                </td>
                <td>
                  <NumberInput aria-label={t('{kind}: birim tutar', { kind: TRAVEL_KIND[r.kind] })} size={12} disabled={!!table} value={table ? String(table.amount) : r.amount} onChange={(v) => set(i, { amount: v })} />
                </td>
                <td>
                  <input aria-label={t('{kind}: para birimi', { kind: TRAVEL_KIND[r.kind] })} size={4} maxLength={3} placeholder={currency} disabled={!!table} value={table ? table.currency : r.currency} onChange={(e) => set(i, { currency: e.target.value.toUpperCase() })} />
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

export default function Travel({ projectKey, canManage }: { projectKey: string; canManage: boolean }) {
  const [d, setD] = useState<ProjectTravel | null>(null)
  const [members, setMembers] = useState<ProjectMember[]>([])
  const [items, setItems] = useState<WorkItem[]>([])
  const [planning, setPlanning] = useState(false)
  const [days, setDays] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const [rates, setRates] = useState<PerDiemRate[]>([])
  const load = useCallback(() => {
    api<ProjectTravel>('GET', `/projects/${projectKey}/travel`)
      .then(setD)
      .catch((e: unknown) => setError(tripError(e)))
  }, [projectKey])
  useEffect(load, [load])
  useEffect(() => {
    if (!canManage) return
    api<{ items: PerDiemRate[] }>('GET', '/per-diem-rates')
      .then((r) => setRates(r.items))
      .catch(() => setRates([]))
    api<{ items: ProjectMember[] }>('GET', `/projects/${projectKey}/members`)
      .then((r) => setMembers(r.items.filter((m) => m.status !== 'disabled')))
      .catch(() => setMembers([]))
    api<{ items: WorkItem[] }>('GET', `/projects/${projectKey}/work-items`)
      .then((r) => setItems(r.items.filter((w) => w.type === 'phase' || w.type === 'milestone')))
      .catch(() => setItems([]))
  }, [projectKey, canManage])

  // run does one write and reloads the figures.
  const run = useCallback(
    async (fn: () => Promise<unknown>) => {
      setError(null)
      try {
        await fn()
        load()
        return true
      } catch (err) {
        setError(tripError(err))
        return false
      }
    },
    [load],
  )

  if (!d) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">{t('Yükleniyor…')}</p>
  const tot = d.total
  return (
    <>
      <div className="tab-tools">
        <ExportButton name={`${projectKey}-${t('seyahat')}`} sheets={() => [budgetSheet(d), tripSheet(tripRows(d.trips))]} />
      </div>
      <div className="viz">
        <Tiles
          items={[
            { k: t('Kalan seyahat bütçesi'), v: money(tot.remaining, d.currency), s: t('bütçe {budget}', { budget: money(tot.budget, d.currency) }), tone: tot.level === 'red' ? 'red' : tot.level === 'amber' ? 'amber' : undefined },
            { k: t('Gerçekleşen'), v: money(tot.actual, d.currency) },
            { k: t('Ayrılmış (aktif seyahatler)'), v: money(tot.reserved, d.currency), s: t('sırada {queued}', { queued: money(tot.queued, d.currency) }) },
            {
              k: t('Kalan seyahat günü'),
              v: d.days.remaining === null ? '—' : num(d.days.remaining),
              s: d.days.budget === null ? t('gün sınırı yok · {used} gün kullanıldı', { used: d.days.used }) : t('{budget} günün {used} günü kullanıldı, {reserved} günü ayrıldı', { budget: d.days.budget, used: d.days.used, reserved: d.days.reserved }),
              tone: d.days.remaining !== null && d.days.remaining < 0 ? 'red' : undefined,
            },
          ]}
        />
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      <TravelTable s={d} />
      {canManage && (
        <p className="muted small">
          {t('Başlıkların bütçesi Bütçe sekmesindeki seyahat kalemlerinden gelir.')}{' '}
          {days === null ? (
            <button className="link" onClick={() => setDays(d.days.budget === null ? '' : String(d.days.budget))}>
              {d.days.budget === null ? t('Seyahat günü sınırı koy') : t('Seyahat günü sınırını değiştir')}
            </button>
          ) : (
            <span className="trip-days">
              <NumberInput aria-label={t('Seyahat günü sınırı')} decimals={0} size={7} placeholder={t('sınırsız')} value={days} onChange={setDays} />{' '}
              <button className="chip" onClick={() => void run(() => api('PUT', `/projects/${projectKey}/travel/settings`, { days: days === '' ? null : Number(days) })).then((ok) => ok && setDays(null))}>
                {t('Kaydet')}
              </button>{' '}
              <button className="link" onClick={() => setDays(null)}>
                {t('Vazgeç')}
              </button>
            </span>
          )}
        </p>
      )}

      <div className="trip-head">
        <h3>{t('Seyahatler')}</h3>
        {canManage && !planning && (
          <button className="primary" onClick={() => setPlanning(true)}>
            {t('Seyahat planla')}
          </button>
        )}
      </div>
      {planning && (
        <PlanForm
          rates={rates}
          members={members}
          items={items}
          currency={d.currency}
          onCancel={() => setPlanning(false)}
          onSave={(body) => run(() => api('POST', `/projects/${projectKey}/trips`, body)).then((ok) => ok && setPlanning(false))}
        />
      )}
      {d.trips.length === 0 && !planning && <p className="muted">{t('Henüz seyahat yok.')}</p>}
      {d.trips.map((trip) => (
        <TripCard rates={rates} key={trip.id} asOf={d.as_of} trip={trip} members={members} canManage={canManage} run={run} />
      ))}
    </>
  )
}

function PlanForm({ members, items, currency, onSave, onCancel, rates }: { rates: PerDiemRate[]; members: ProjectMember[]; items: WorkItem[]; currency: string; onSave: (body: object) => Promise<unknown>; onCancel: () => void }) {
  const [f, setF] = useState({ purpose: '', city: '', country: 'TR', work_item: '', note: '', from: '', to: '' })
  const [visa, setVisa] = useState(false)
  const [who, setWho] = useState<string[]>([])
  const [rows, setRows] = useState<CostRow[]>(emptyRows)
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    const costs = costsOf(rows, f.from, f.to, currency, rateOf(rates, f.country))
    await onSave({
      purpose: f.purpose,
      city: f.city,
      country: f.country,
      work_item: f.work_item || null,
      note: f.note || null,
      travellers: who.map((user_id) => ({ user_id, start_date: f.from, end_date: f.to, costs, visa_required: visa })),
    })
    setBusy(false)
  }

  return (
    <form className="panel trip-form" onSubmit={(e) => void submit(e)}>
      <h3>{t('Yeni seyahat')}</h3>
      <div className="trip-fields">
        <label className="wide">
          {t('Amaç')}
          <input required maxLength={200} placeholder={t('ör. Müşteri kabul testi')} value={f.purpose} onChange={(e) => setF({ ...f, purpose: e.target.value })} />
        </label>
        <label>
          {t('Şehir')}
          <input required maxLength={100} value={f.city} onChange={(e) => setF({ ...f, city: e.target.value })} />
        </label>
        <label>
          {t('Ülke')}
          <select value={f.country} onChange={(e) => setF({ ...f, country: e.target.value })}>
            {COUNTRIES.map((c) => (
              <option key={c.code} value={c.code}>
                {c.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t('Gidiş')}
          <input type="date" required value={f.from} onChange={(e) => setF({ ...f, from: e.target.value, to: f.to && f.to >= e.target.value ? f.to : e.target.value })} />
        </label>
        <label>
          {t('Dönüş')}
          <input type="date" required min={f.from} value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} />
        </label>
        <label>
          {t('Faz veya kilometre taşı')}
          <select value={f.work_item} onChange={(e) => setF({ ...f, work_item: e.target.value })}>
            <option value="">{t('Proje geneli')}</option>
            {items.map((w) => (
              <option key={w.id} value={w.id}>
                {w.wbs} {w.title}
              </option>
            ))}
          </select>
        </label>
        <label className="wide">
          {t('Not')}
          <input maxLength={2000} value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} />
        </label>
      </div>
      <fieldset className="trip-who">
        <legend>{t('Kimler gidiyor?')}</legend>
        {members.map((m) => (
          <label key={m.user_id}>
            <input type="checkbox" checked={who.includes(m.user_id)} onChange={(e) => setWho(e.target.checked ? [...who, m.user_id] : who.filter((x) => x !== m.user_id))} /> {m.display_name}
          </label>
        ))}
        {members.length === 0 && <span className="muted">{t('Önce Ekip sekmesinden projeye kişi ekleyin.')}</span>}
      </fieldset>
      <label className="trip-check">
        <input type="checkbox" checked={visa} onChange={(e) => setVisa(e.target.checked)} /> {t('Vize gerekiyor')}
        <span className="muted small">{t('Kişiye göre değişiyorsa kaydettikten sonra kişinin satırında ayarlayın.')}</span>
      </label>
      <h4>{t('Kişi başına tahmini gider')}</h4>
      <CostRows rows={rows} onChange={setRows} from={f.from} to={f.to} currency={currency} rate={rateOf(rates, f.country)} />
      <p className="muted small">
        {f.from && f.to ? t('{n} gün. Miktarı boş bırakırsanız tarihlerden hesaplanır.', { n: dayCount(f.from, f.to) }) : t('Miktarı boş bırakırsanız tarihlerden hesaplanır.')} {t('Tarihleri ve giderleri kaydettikten sonra her kişi için ayrı değiştirebilirsiniz.')}
      </p>
      <div className="help-actions">
        <button className="primary" disabled={busy || who.length === 0}>
          {t('Taslak olarak kaydet')}
        </button>
        <button type="button" className="link" onClick={onCancel}>
          {t('Vazgeç')}
        </button>
      </div>
    </form>
  )
}

type Run = (fn: () => Promise<unknown>) => Promise<boolean>

function TripCard({ asOf, trip, members, canManage, run, rates }: { rates: PerDiemRate[]; asOf: string; trip: Trip; members: ProjectMember[]; canManage: boolean; run: Run }) {
  const [edit, setEdit] = useState<{ purpose: string; city: string; country: string; note: string } | null>(null)
  const [adding, setAdding] = useState('')
  const drafts = trip.travellers.filter((v) => v.status === 'draft')
  const deletable = trip.travellers.every((v) => (v.status === 'draft' || v.status === 'cancelled') && v.expenses.length === 0)
  const free = members.filter((m) => !trip.travellers.some((v) => v.user_id === m.user_id && v.status !== 'cancelled'))
  const model = trip.travellers[0]

  return (
    <article className="trip-card">
      <header>
        <h3>
          {trip.city}, {countryName(trip.country)}
        </h3>
        <span className="muted">{trip.purpose}</span>
        {canManage && (
          <span className="trip-tools">
            <button className="link" onClick={() => setEdit({ purpose: trip.purpose, city: trip.city, country: trip.country, note: trip.note ?? '' })}>
              {t('Düzenle')}
            </button>
            {deletable && (
              <button className="link" onClick={() => void run(() => api('DELETE', `/trips/${trip.id}`))}>
                {t('Sil')}
              </button>
            )}
          </span>
        )}
      </header>
      {trip.work_item_key && (
        <p className="muted small">
          {trip.work_item_key} {trip.work_item_title}
        </p>
      )}
      {trip.note && !edit && <p className="trip-note">{trip.note}</p>}
      {edit && (
        <form
          className="trip-fields"
          onSubmit={(e) => {
            e.preventDefault()
            void run(() => api('PATCH', `/trips/${trip.id}`, { ...edit, note: edit.note || null })).then((ok) => ok && setEdit(null))
          }}
        >
          <label className="wide">
            {t('Amaç')}
            <input required maxLength={200} value={edit.purpose} onChange={(e) => setEdit({ ...edit, purpose: e.target.value })} />
          </label>
          <label>
            {t('Şehir')}
            <input required maxLength={100} value={edit.city} onChange={(e) => setEdit({ ...edit, city: e.target.value })} />
          </label>
          <label>
            {t('Ülke')}
            <select value={edit.country} onChange={(e) => setEdit({ ...edit, country: e.target.value })}>
              {COUNTRIES.map((c) => (
                <option key={c.code} value={c.code}>
                  {c.name}
                </option>
              ))}
            </select>
          </label>
          <label className="wide">
            {t('Not')}
            <input maxLength={2000} value={edit.note} onChange={(e) => setEdit({ ...edit, note: e.target.value })} />
          </label>
          <p className="muted small wide">{t('Şehir veya ülke değişirse planı kabul etmiş kişilerden yeniden yanıt istenir.')}</p>
          <div className="help-actions">
            <button className="primary">{t('Kaydet')}</button>
            <button type="button" className="link" onClick={() => setEdit(null)}>
              {t('Vazgeç')}
            </button>
          </div>
        </form>
      )}
      <div className="table-scroll">
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Kişi')}</th>
              <th>{t('Tarih')}</th>
              <th className="num">{t('Gün')}</th>
              <th>{t('Durum')}</th>
              <th className="num">{t('Tahmin')}</th>
              <th className="num">{t('Gerçekleşen')}</th>
              {canManage && <th />}
            </tr>
          </thead>
          <tbody>
            {trip.travellers.map((v) => (
              <TravellerRows rates={rates} key={v.id} asOf={asOf} v={v} trip={trip} canManage={canManage} run={run} />
            ))}
          </tbody>
        </table>
      </div>
      {canManage && (
        <div className="help-actions">
          {drafts.length > 1 && (
            <button className="chip" onClick={() => void run(async () => { for (const v of drafts) await api('POST', `/trip-travellers/${v.id}/send`, {}) })}>
              {t('Tüm taslakları gönder ({n})', { n: drafts.length })}
            </button>
          )}
          {free.length > 0 && model && (
            <select
              aria-label={t('Kişi ekle')}
              value={adding}
              onChange={(e) => {
                const user_id = e.target.value
                setAdding('')
                // Same dates and estimates as the first person; both can be changed after.
                if (user_id) void run(() => api('POST', `/trips/${trip.id}/travellers`, { user_id, start_date: model.start_date, end_date: model.end_date, costs: costsOf(rowsOf(model.costs), model.start_date, model.end_date, trip.currency, rateOf(rates, trip.country)), visa_required: model.visa_required }))
              }}
            >
              <option value="">{t('+ Kişi ekle')}</option>
              {free.map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {m.display_name}
                </option>
              ))}
            </select>
          )}
        </div>
      )}
    </article>
  )
}

function TravellerRows({ asOf, v, trip, canManage, run, rates }: { rates: PerDiemRate[]; asOf: string; v: TripTraveller; trip: Trip; canManage: boolean; run: Run }) {
  const [open, setOpen] = useState(false)
  const [confirm, setConfirm] = useState<'activate' | 'cancel' | null>(null)
  const move = (step: string) => run(() => api('POST', `/trip-travellers/${v.id}/${step}`, {})).then(() => setConfirm(null))
  const over = v.over_budget.map((k) => TRAVEL_KIND[k]).join(', ')
  const warnings = [
    ...v.conflicts.map((c) => (c.kind === 'leave' ? t('İzinli: {from} – {to}', { from: dmy(c.start_date), to: dmy(c.end_date) }) : t('Başka seyahatte: {from} – {to}', { from: dmy(c.start_date), to: dmy(c.end_date) }))),
    ...(canManage && over ? [t('Bütçe yetmiyor: {kinds}', { kinds: over })] : []),
  ]
  return (
    <>
      <tr>
        <td>
          <button className="link" aria-expanded={open} onClick={() => setOpen(!open)}>
            {open ? '▾' : '▸'} {v.name}
          </button>
          {warnings.map((w) => (
            <div key={w} className="trip-warn">
              {w}
            </div>
          ))}
          {v.status === 'draft' && v.decline_reason && <div className="trip-warn">{t('Reddetti: {reason}', { reason: v.decline_reason })}</div>}
        </td>
        <td>
          {dmy(v.start_date)} – {dmy(v.end_date)}
        </td>
        <td className="num">{v.days}</td>
        <td>
          <span className={`lvl ${TRIP_TONE[v.status]}`}>{TRIP_STATUS[v.status]}</span>
          {v.documents && v.documents.status !== 'not_needed' && <div className={`lvl trip-docs ${DOC_TONE[v.documents.status]}`}>{DOC_STATUS[v.documents.status]}</div>}
        </td>
        <td className="num">{money(v.estimate, trip.currency)}</td>
        <td className="num">{money(v.actual, trip.currency)}</td>
        {canManage && (
          <td className="trip-actions">
            {confirm === null && v.status === 'draft' && (
              <>
                <button className="chip" onClick={() => void move('send')}>
                  {t('Kişiye gönder')}
                </button>
                {v.expenses.length === 0 && (
                  <button className="link" onClick={() => void run(() => api('DELETE', `/trip-travellers/${v.id}`))}>
                    {t('Çıkar')}
                  </button>
                )}
              </>
            )}
            {confirm === null && v.status === 'accepted' && (
              <button className="primary" onClick={() => (over ? setConfirm('activate') : void move('activate'))}>
                {t('Aktifleştir')}
              </button>
            )}
            {confirm === null && v.status === 'active' && v.start_date <= asOf && (
              <button className="chip" onClick={() => void move('complete')}>
                {t('Tamamla')}
              </button>
            )}
            {confirm === null && (v.status === 'pending' || v.status === 'accepted' || v.status === 'active') && (
              <button className="link" onClick={() => setConfirm('cancel')}>
                {t('İptal et')}
              </button>
            )}
            {confirm && (
              <span className="trip-confirm">
                {confirm === 'activate' ? t('{kinds} bütçesi aşılacak.', { kinds: over }) : t('Seyahat iptal edilsin mi?')}{' '}
                <button className="chip" onClick={() => void move(confirm)}>
                  {confirm === 'activate' ? t('Yine de aktifleştir') : t('Evet, iptal et')}
                </button>{' '}
                <button className="link" onClick={() => setConfirm(null)}>
                  {t('Vazgeç')}
                </button>
              </span>
            )}
          </td>
        )}
      </tr>
      {open && (
        <tr className="trip-detail">
          <td colSpan={canManage ? 7 : 6}>
            <TravellerDetail rates={rates} key={`${v.start_date}${v.end_date}${v.status}`} v={v} trip={trip} canManage={canManage} run={run} />
          </td>
        </tr>
      )}
    </>
  )
}

function TravellerDetail({ v, trip, canManage, run, rates }: { rates: PerDiemRate[]; v: TripTraveller; trip: Trip; canManage: boolean; run: Run }) {
  const editable = canManage && v.status !== 'done' && v.status !== 'cancelled'
  const [dates, setDates] = useState({ from: v.start_date, to: v.end_date })
  const [visa, setVisa] = useState(v.visa_required)
  const [rows, setRows] = useState(() => rowsOf(v.costs))
  const [x, setX] = useState({ date: v.start_date, kind: 'ticket' as TravelKind, amount: '', currency: '', description: '' })
  // Active: the amount fixed on activation.
  const fixed = v.status === 'active' ? v.costs.find((c) => c.from_table) : undefined
  const rate = fixed ? { amount: fixed.unit_amount, currency: fixed.currency } : rateOf(rates, trip.country)
  const asked = v.status === 'pending' || v.status === 'accepted' || v.status === 'active'
  const moved = dates.from !== v.start_date || dates.to !== v.end_date

  return (
    <div className="trip-detail-grid">
      <section>
        <h4>{t('Plan ve tahmini gider')}</h4>
        {editable ? (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void run(() => api('PATCH', `/trip-travellers/${v.id}`, { start_date: dates.from, end_date: dates.to, costs: costsOf(rows, dates.from, dates.to, trip.currency, rate), visa_required: visa }))
            }}
          >
            <div className="trip-fields">
              <label>
                {t('Gidiş')}
                <input type="date" required value={dates.from} onChange={(e) => setDates({ ...dates, from: e.target.value })} />
              </label>
              <label>
                {t('Dönüş')}
                <input type="date" required min={dates.from} value={dates.to} onChange={(e) => setDates({ ...dates, to: e.target.value })} />
              </label>
            </div>
            <label className="trip-check">
              <input type="checkbox" checked={visa} onChange={(e) => setVisa(e.target.checked)} /> {t('Vize gerekiyor')}
            </label>
            <CostRows rows={rows} onChange={setRows} from={dates.from} to={dates.to} currency={trip.currency} rate={rate} />
            {moved && asked && <p className="trip-warn">{t('Tarih değiştiği için kişiden yeniden yanıt istenecek.')}</p>}
            <button className="chip">{t('Planı kaydet')}</button>
          </form>
        ) : v.costs.length === 0 ? (
          <p className="muted small">{t('Tahmini gider girilmemiş.')}</p>
        ) : (
          <ul className="trip-costs">
            {v.costs.map((c, i) => (
              <li key={i}>
                <span>{TRAVEL_KIND[c.kind]}</span>
                <span className="muted">
                  {num(c.quantity)} {TRAVEL_UNIT[c.kind]} × {money(c.unit_amount, c.currency)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section>
        <h4>{t('Gerçekleşen giderler')}</h4>
        {v.expenses.length === 0 && <p className="muted small">{t('Henüz gider yok.')}</p>}
        <ul className="trip-costs">
          {v.expenses.map((e) => (
            <li key={e.id}>
              <span>
                {dmy(e.date)} · {TRAVEL_KIND[e.kind]} <span className="muted small">{e.description}</span>
              </span>
              <span>
                {money(e.amount, e.currency)}{' '}
                {canManage && !e.locked && (
                  <button className="link" onClick={() => void run(() => api('DELETE', `/cost-entries/${e.id}`))}>
                    {t('Sil')}
                  </button>
                )}
              </span>
            </li>
          ))}
        </ul>
        {canManage && v.status !== 'draft' && (
          <form
            className="trip-fields"
            onSubmit={(e) => {
              e.preventDefault()
              void run(() => api('POST', `/trip-travellers/${v.id}/expenses`, { ...x, amount: Number(x.amount), currency: x.currency || trip.currency })).then((ok) => ok && setX({ ...x, amount: '', description: '' }))
            }}
          >
            <label>
              {t('Tarih')}
              <input type="date" required value={x.date} onChange={(e) => setX({ ...x, date: e.target.value })} />
            </label>
            <label>
              {t('Gider')}
              <select value={x.kind} onChange={(e) => setX({ ...x, kind: e.target.value as TravelKind })}>
                {TRAVEL_KINDS.map((k) => (
                  <option key={k} value={k}>
                    {TRAVEL_KIND[k]}
                  </option>
                ))}
              </select>
            </label>
            <label>
              {t('Tutar')}
              <NumberInput required value={x.amount} onChange={(a) => setX({ ...x, amount: a })} />
            </label>
            <label>
              {t('Para birimi')}
              <input maxLength={3} placeholder={trip.currency} value={x.currency} onChange={(e) => setX({ ...x, currency: e.target.value.toUpperCase() })} />
            </label>
            <label className="wide">
              {t('Açıklama')}
              <input maxLength={300} value={x.description} onChange={(e) => setX({ ...x, description: e.target.value })} />
            </label>
            <div className="help-actions">
              <button className="chip">{t('Gider ekle')}</button>
            </div>
          </form>
        )}
      </section>
    </div>
  )
}
