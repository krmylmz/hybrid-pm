import type { TravelReport, TravelSummary, Trip } from './api'
import { t } from './i18n'
import { LEVEL_TEXT, TRAVEL_KIND, TRIP_STATUS, countryName } from './travelText'
import { sheet, type Sheet } from './xlsx'

// Excel sheets of the travel tab and the travel report (ADR 0050, ADR 0052).

type TripRow = TravelReport['trips'][number]

export function budgetSheet(s: TravelSummary): Sheet {
  return sheet(t('Seyahat bütçesi'), [
    { label: t('Başlık'), width: 24, value: (r) => (r.kind ? TRAVEL_KIND[r.kind] : t('Toplam')) },
    { label: t('Bütçe'), kind: 'money', value: (r) => r.budget },
    { label: t('Gerçekleşen'), kind: 'money', value: (r) => r.actual },
    { label: t('Ayrılmış'), kind: 'money', value: (r) => r.reserved },
    { label: t('Kalan'), kind: 'money', value: (r) => r.remaining },
    { label: t('Sırada'), kind: 'money', value: (r) => r.queued },
    { label: t('Para birimi'), width: 12, value: () => s.currency },
    { label: t('Durum'), value: (r) => LEVEL_TEXT[r.level] },
  ], [...s.kinds, s.total])
}

export function tripSheet(rows: TripRow[]): Sheet {
  return sheet(t('Seyahatler'), [
    { label: t('Kişi'), width: 26, value: (r) => r.name },
    { label: t('Proje'), width: 12, value: (r) => r.project_key },
    { label: t('Şehir'), width: 18, value: (r) => r.city },
    { label: t('Ülke'), width: 18, value: (r) => countryName(r.country) },
    { label: t('Amaç'), width: 40, value: (r) => r.purpose },
    { label: t('Gidiş'), kind: 'date', value: (r) => r.start_date },
    { label: t('Dönüş'), kind: 'date', value: (r) => r.end_date },
    { label: t('Gün'), kind: 'int', value: (r) => r.days },
    { label: t('Durum'), width: 18, value: (r) => TRIP_STATUS[r.status] },
    { label: t('Tahmin'), kind: 'money', value: (r) => r.estimate },
    { label: t('Gerçekleşen'), kind: 'money', value: (r) => r.actual },
    { label: t('Para birimi'), width: 12, value: (r) => r.currency },
  ], rows)
}

// tripRows flattens the project's trips to one row per traveller.
export function tripRows(trips: Trip[]): TripRow[] {
  return trips.flatMap((x) => x.travellers.map((v) => ({ ...v, project_key: x.project_key, purpose: x.purpose, city: x.city, country: x.country, currency: x.currency })))
}

export function projectSheet(rows: TravelReport['projects'], cur: string): Sheet {
  return sheet(t('Projeler'), [
    { label: t('Proje'), width: 12, value: (p) => p.project_key },
    { label: t('Ad'), width: 40, value: (p) => p.project_name },
    { label: t('Bütçe'), kind: 'money', value: (p) => p.total.budget },
    { label: t('Gerçekleşen'), kind: 'money', value: (p) => p.total.actual },
    { label: t('Ayrılmış'), kind: 'money', value: (p) => p.total.reserved },
    { label: t('Kalan'), kind: 'money', value: (p) => p.total.remaining },
    { label: t('Para birimi'), width: 12, value: (p) => p.currency },
    { label: t('Kalan ({cur})', { cur }), kind: 'money', width: 18, value: (p) => p.reporting?.remaining },
    { label: t('Kalan gün'), kind: 'int', value: (p) => p.days.remaining },
    { label: t('Durum'), value: (p) => LEVEL_TEXT[p.total.level] },
  ], rows)
}
