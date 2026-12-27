import { money, type TravelSummary } from './api'
import { t } from './i18n'
import { LEVEL_TEXT, TRAVEL_KIND } from './travelText'

// The travel budget per heading (ADR 0052): project tab, budget tab.
export function TravelTable({ s }: { s: TravelSummary }) {
  const rows = [...s.kinds.map((k) => ({ ...k, label: k.kind ? TRAVEL_KIND[k.kind] : '' })), { ...s.total, label: t('Toplam') }]
  return (
    <>
      <div className="table-scroll">
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Gider başlığı')}</th>
              <th className="num">{t('Bütçe')}</th>
              <th className="num">{t('Gerçekleşen')}</th>
              <th className="num" title={t('Aktif seyahatlerin henüz harcanmamış tahmini')}>{t('Ayrılmış')}</th>
              <th className="num" title={t('Bütçe − gerçekleşen − ayrılmış')}>{t('Kalan')}</th>
              <th className="num" title={t('Yanıt bekleyen ve onaylanmış, henüz aktif olmayan planlar')}>{t('Sırada')}</th>
              <th>{t('Durum')}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.kind || 'total'} style={r.kind ? undefined : { fontWeight: 600 }}>
                <td>{r.label}</td>
                <td className="num">{money(r.budget, s.currency)}</td>
                <td className="num">{money(r.actual, s.currency)}</td>
                <td className="num">{money(r.reserved, s.currency)}</td>
                <td className="num">{money(r.remaining, s.currency)}</td>
                <td className="num">{money(r.queued, s.currency)}</td>
                <td>{r.level === 'none' ? <span className="muted">—</span> : <span className={`lvl ${r.level}`}>{LEVEL_TEXT[r.level]}</span>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <MissingFX pairs={s.missing_fx} />
    </>
  )
}

export function MissingFX({ pairs }: { pairs: string[] }) {
  if (pairs.length === 0) return null
  return <p className="error small">{t('Kur eksik: {pairs}. Bu para birimindeki tutarlar hesaba katılmadı; kuru Ayarlar ekranından girin.', { pairs: pairs.join(', ').replaceAll('->', ' → ') })}</p>
}
