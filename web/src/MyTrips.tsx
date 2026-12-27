import { useCallback, useEffect, useState } from 'react'
import { api, money, type Trip } from './api'
import { t, dmy, num } from './i18n'
import { MyDocuments } from './TravelDocuments'
import { DOC_ADVICE, TRAVEL_KIND, TRAVEL_UNIT, TRIP_STATUS, TRIP_TONE, countryName, tripError } from './travelText'

// "Seyahatlerim" (ADR 0052): trips planned for the caller. A plan waits for
// their answer; the project manager activates it once they accept.
export default function MyTrips() {
  const [items, setItems] = useState<Trip[] | null>(null)
  const [declining, setDeclining] = useState<{ id: string; reason: string } | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    api<{ items: Trip[] }>('GET', '/my-trips')
      .then((r) => setItems(r.items))
      .catch((e: unknown) => setError(tripError(e)))
  }, [])
  useEffect(load, [load])

  async function answer(id: string, path: 'accept' | 'decline', body: object) {
    setError(null)
    try {
      await api('POST', `/trip-travellers/${id}/${path}`, body)
      setDeclining(null)
      load()
    } catch (err) {
      setError(tripError(err))
    }
  }

  // Plans waiting for an answer come first.
  const rows = (items ?? []).flatMap((trip) => trip.travellers.map((v) => ({ trip, v }))).sort((a, b) => Number(b.v.status === 'pending') - Number(a.v.status === 'pending'))
  return (
    <section>
      <p className="muted">{t('Sizin için planlanan seyahatler. Planı kabul ederseniz proje yöneticisi seyahati aktifleştirir.')}</p>
      {error && <p className="error" role="alert">{error}</p>}
      {items && rows.length === 0 && <p className="muted">{t('Planlanmış seyahatiniz yok.')}</p>}
      {rows.map(({ trip, v }) => (
        <article key={v.id} className="trip-card">
          <header>
            <h3>
              {trip.city}, {countryName(trip.country)}
            </h3>
            <span className={`lvl ${TRIP_TONE[v.status]}`}>{TRIP_STATUS[v.status]}</span>
          </header>
          <p>
            {dmy(v.start_date)} – {dmy(v.end_date)} · {t('{n} gün', { n: v.days })} · {trip.purpose}
          </p>
          <p className="muted small">
            {trip.project_key} · {trip.project_name}
            {trip.created_by && <> · {t('Planlayan: {name}', { name: trip.created_by })}</>}
          </p>
          {trip.note && <p className="trip-note">{trip.note}</p>}
          {v.costs.length > 0 && (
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
          {v.conflicts.map((c, i) => (
            <p key={i} className="trip-warn">
              {c.kind === 'leave' ? t('Bu tarihlerde izniniz var: {from} – {to}', { from: dmy(c.start_date), to: dmy(c.end_date) }) : t('Bu tarihlerde başka bir seyahatiniz var: {from} – {to}', { from: dmy(c.start_date), to: dmy(c.end_date) })}
            </p>
          ))}
          {v.documents?.checks?.map((c) =>
            c.status === 'ok' ? null : (
              <p key={c.kind} className="trip-warn">
                {DOC_ADVICE[c.kind][c.status]}
              </p>
            ),
          )}
          {v.status === 'pending' && declining?.id !== v.id && (
            <div className="help-actions">
              <button className="primary" onClick={() => void answer(v.id, 'accept', {})}>
                {t('Kabul et')}
              </button>
              <button className="chip" onClick={() => setDeclining({ id: v.id, reason: '' })}>
                {t('Reddet')}
              </button>
            </div>
          )}
          {declining?.id === v.id && (
            <form
              className="help-close"
              onSubmit={(e) => {
                e.preventDefault()
                void answer(v.id, 'decline', { reason: declining.reason })
              }}
            >
              <textarea rows={2} required autoFocus maxLength={1000} aria-label={t('Ret gerekçesi')} placeholder={t('Neden uygun değil? (ör. tarih, vize)')} value={declining.reason} onChange={(e) => setDeclining({ id: v.id, reason: e.target.value })} />
              <div className="help-actions">
                <button className="primary">{t('Gerekçeyle reddet')}</button>
                <button type="button" className="link" onClick={() => setDeclining(null)}>
                  {t('Vazgeç')}
                </button>
              </div>
            </form>
          )}
        </article>
      ))}
      <MyDocuments onSaved={load} />
    </section>
  )
}
