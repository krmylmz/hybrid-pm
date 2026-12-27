import { Fragment, useEffect, useState } from 'react'
import { api, money, type Portfolio, type TravelReport as Report } from '../api'
import { t, dmy, num } from '../i18n'
import { BarList, Tiles } from '../charts'
import { MissingFX, TravelTable } from '../TravelTable'
import { LEVEL_TEXT, TRAVEL_KIND, TRIP_STATUS, TRIP_TONE, countryName } from '../travelText'

// Travel report (ADR 0052): every project's travel budget, what is spent,
// reserved and left, and who travels when; both download as Excel.
export default function TravelReport() {
  const [portfolios, setPortfolios] = useState<Portfolio[]>([])
  const [portfolio, setPortfolio] = useState('')
  const [data, setData] = useState<Report | null>(null)
  const [open, setOpen] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: Portfolio[] }>('GET', '/portfolios')
      .then((r) => setPortfolios(r.items))
      .catch(() => setPortfolios([]))
  }, [])
  const q = portfolio ? `portfolio=${portfolio}&` : ''
  useEffect(() => {
    api<Report>('GET', `/reports/travel?${q}`)
      .then((r) => {
        setData(r)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }, [q])

  const cur = data?.currency ?? ''
  const whole = (v: number) => `${num(v, 0)} ${cur}`
  const withTravel = (data?.projects ?? []).filter((p) => p.reporting && (p.reporting.budget > 0 || p.reporting.actual > 0 || p.reporting.reserved > 0))
  // Projects without any travel only get a count under the table.
  const listed = (data?.projects ?? []).filter((p) => p.total.level !== 'none' || p.total.queued > 0 || p.days.budget !== null || p.days.used > 0)
  const rest = (data?.projects.length ?? 0) - listed.length
  return (
    <section>
      <div className="inline-form">
        <select aria-label={t('Portföy')} value={portfolio} onChange={(e) => setPortfolio(e.target.value)}>
          <option value="">{t('Tüm projeler')}</option>
          {portfolios.map((f) => (
            <option key={f.id} value={f.id}>
              {f.name}
            </option>
          ))}
        </select>
        <a className="chip" href={`/api/v1/reports/travel?${q}format=xlsx`}>
          {t('Projeleri Excel indir')}
        </a>
        <a className="chip" href={`/api/v1/reports/travel?${q}view=trips&format=xlsx`}>
          {t('Seyahatleri Excel indir')}
        </a>
      </div>
      {error && <p className="error">{error}</p>}
      {data && data.projects.length === 0 && <p className="muted">{t('Görebildiğiniz proje yok.')}</p>}
      {data && data.projects.length > 0 && (
        <div className="viz">
          <Tiles
            items={[
              { k: t('Kalan seyahat bütçesi'), v: whole(data.total.remaining), s: t('bütçe {budget}', { budget: whole(data.total.budget) }), tone: data.total.level === 'red' ? 'red' : data.total.level === 'amber' ? 'amber' : undefined },
              { k: t('Gerçekleşen'), v: whole(data.total.actual) },
              { k: t('Ayrılmış (aktif seyahatler)'), v: whole(data.total.reserved), s: t('sırada {queued}', { queued: whole(data.total.queued) }) },
              { k: t('Kalan seyahat günü'), v: data.days.remaining === null ? '—' : num(data.days.remaining), s: t('{used} gün kullanıldı, {reserved} gün ayrıldı', { used: data.days.used, reserved: data.days.reserved }) },
            ]}
          />
          <MissingFX pairs={data.missing_fx} />
          <div className="viz-grid">
            <div className="viz-card">
              <h3>{t('Projelere göre ({cur})', { cur })}</h3>
              <BarList
                label={t('Projelerin seyahat bütçesi: gerçekleşen, ayrılmış ve kalan')}
                stacked
                series={[
                  { key: 'actual', label: t('Gerçekleşen'), color: 'var(--series-1)' },
                  { key: 'reserved', label: t('Ayrılmış'), color: 'var(--series-4)' },
                  { key: 'left', label: t('Kalan'), color: 'var(--border)' },
                ]}
                format={(v) => num(v, 0)}
                rows={withTravel.map((p) => ({ key: p.project_key, label: p.project_key, values: [p.reporting!.actual, p.reporting!.reserved, Math.max(0, p.reporting!.remaining)] }))}
              />
              {withTravel.length === 0 && <p className="muted small">{t('Seyahat bütçesi girilmiş proje yok.')}</p>}
            </div>
            <div className="viz-card">
              <h3>{t('Gider başlıklarına göre ({cur})', { cur })}</h3>
              <BarList
                label={t('Başlıkların bütçesi: gerçekleşen, ayrılmış ve kalan')}
                stacked
                series={[
                  { key: 'actual', label: t('Gerçekleşen'), color: 'var(--series-1)' },
                  { key: 'reserved', label: t('Ayrılmış'), color: 'var(--series-4)' },
                  { key: 'left', label: t('Kalan'), color: 'var(--border)' },
                ]}
                format={(v) => num(v, 0)}
                rows={data.kinds.map((k) => ({ key: k.kind, label: k.kind ? TRAVEL_KIND[k.kind] : '', values: [k.actual, k.reserved, Math.max(0, k.remaining)] }))}
              />
            </div>
          </div>
          <h3>{t('Projeler')}</h3>
          <div className="table-scroll">
            <table className="grid">
              <thead>
                <tr>
                  <th>{t('Proje')}</th>
                  <th className="num">{t('Bütçe')}</th>
                  <th className="num">{t('Gerçekleşen')}</th>
                  <th className="num">{t('Ayrılmış')}</th>
                  <th className="num">{t('Kalan')}</th>
                  <th className="num">{t('Kalan ({cur})', { cur })}</th>
                  <th className="num">{t('Kalan gün')}</th>
                  <th>{t('Durum')}</th>
                </tr>
              </thead>
              <tbody>
                {listed.map((p) => (
                  <Fragment key={p.project_key}>
                    <tr>
                      <td>
                        <button className="link" aria-expanded={open === p.project_key} onClick={() => setOpen(open === p.project_key ? null : p.project_key)}>
                          {open === p.project_key ? '▾' : '▸'} <b>{p.project_key}</b>
                        </button>{' '}
                        {p.project_name}
                      </td>
                      <td className="num">{money(p.total.budget, p.currency)}</td>
                      <td className="num">{money(p.total.actual, p.currency)}</td>
                      <td className="num">{money(p.total.reserved, p.currency)}</td>
                      <td className="num">{money(p.total.remaining, p.currency)}</td>
                      <td className="num">{p.reporting ? money(p.reporting.remaining) : '—'}</td>
                      <td className="num">{p.days.remaining === null ? '—' : `${p.days.remaining} / ${p.days.budget}`}</td>
                      <td>{p.total.level === 'none' ? <span className="muted">—</span> : <span className={`lvl ${p.total.level}`}>{LEVEL_TEXT[p.total.level]}</span>}</td>
                    </tr>
                    {open === p.project_key && (
                      <tr className="trip-detail">
                        <td colSpan={8}>
                          <TravelTable s={p} />
                        </td>
                      </tr>
                    )}
                  </Fragment>
                ))}
              </tbody>
            </table>
          </div>
          {rest > 0 && <p className="muted small">{t('{n} projede seyahat bütçesi veya seyahat yok.', { n: rest })}</p>}
          <h3>{t('Kim, nerede, ne zaman?')}</h3>
          {data.trips.length === 0 ? (
            <p className="muted">{t('Henüz seyahat yok.')}</p>
          ) : (
            <div className="table-scroll">
              <table className="grid">
                <thead>
                  <tr>
                    <th>{t('Kişi')}</th>
                    <th>{t('Proje')}</th>
                    <th>{t('Yer')}</th>
                    <th>{t('Amaç')}</th>
                    <th>{t('Tarih')}</th>
                    <th className="num">{t('Gün')}</th>
                    <th>{t('Durum')}</th>
                    <th className="num">{t('Tahmin')}</th>
                    <th className="num">{t('Gerçekleşen')}</th>
                  </tr>
                </thead>
                <tbody>
                  {data.trips.map((x, i) => (
                    <tr key={i}>
                      <td>{x.name}</td>
                      <td>{x.project_key}</td>
                      <td>
                        {x.city}, {countryName(x.country)}
                      </td>
                      <td>{x.purpose}</td>
                      <td>
                        {dmy(x.start_date)} – {dmy(x.end_date)}
                      </td>
                      <td className="num">{x.days}</td>
                      <td>
                        <span className={`lvl ${TRIP_TONE[x.status]}`}>{TRIP_STATUS[x.status]}</span>
                      </td>
                      <td className="num">{money(x.estimate, x.currency)}</td>
                      <td className="num">{money(x.actual, x.currency)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {data.truncated && <p className="muted small">{t('İlk 200 proje gösteriliyor.')}</p>}
        </div>
      )}
    </section>
  )
}
