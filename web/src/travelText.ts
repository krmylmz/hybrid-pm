import { ApiError, type TravelDocument, type TravelFigures, type TravelKind, type TripDocuments, type TripStatus } from './api'
import { t, lang } from './i18n'

// Words of the travel screens (ADR 0052).

export const TRAVEL_KINDS: TravelKind[] = ['ticket', 'accommodation', 'per_diem', 'vehicle', 'visa', 'other']

export const TRAVEL_KIND: Record<TravelKind, string> = {
  ticket: t('Bilet'),
  accommodation: t('Konaklama'),
  per_diem: t('Harcırah'),
  vehicle: t('Araç kiralama'),
  visa: t('Vize başvurusu'),
  other: t('Diğer'),
}

// What one unit of a heading is.
export const TRAVEL_UNIT: Record<TravelKind, string> = {
  ticket: t('adet'),
  accommodation: t('gece'),
  per_diem: t('gün'),
  vehicle: t('gün'),
  visa: t('başvuru'),
  other: t('adet'),
}

export const TRIP_STATUS: Record<TripStatus, string> = {
  draft: t('Taslak'),
  pending: t('Yanıt bekliyor'),
  accepted: t('Onaylandı'),
  active: t('Aktif'),
  done: t('Tamamlandı'),
  cancelled: t('İptal'),
}

export const TRIP_TONE: Record<TripStatus, string> = { draft: '', pending: 'amber', accepted: 'green', active: 'blue', done: '', cancelled: '' }

export const DOC_STATUS: Record<TripDocuments['status'], string> = { not_needed: t('Belge gerekmiyor'), ok: t('Belgeler uygun'), expiring: t('Belge süresi doluyor'), missing: t('Belge eksik') }

export const DOC_TONE: Record<TripDocuments['status'], string> = { not_needed: '', ok: 'green', expiring: 'amber', missing: 'red' }

export const DOC_KIND: Record<TravelDocument['kind'], string> = { passport: t('Pasaport'), visa: t('Vize'), residence: t('Oturum izni'), licence: t('Ehliyet') }

// What the traveller has to do about a check that is not ok.
export const DOC_ADVICE: Record<'passport' | 'visa' | 'licence', { expiring: string; missing: string }> = {
  passport: { expiring: t('Pasaportunuzun süresi dönüşten sonraki 6 ay içinde doluyor; bazı ülkeler kabul etmez.'), missing: t('Dönüş gününe kadar geçerli bir pasaport girilmemiş.') },
  visa: { expiring: '', missing: t('Bu ülke ve tarihler için geçerli bir vize veya oturum izni girilmemiş.') },
  licence: { expiring: '', missing: t('Araç kiralanacak; dönüş gününe kadar geçerli bir otomobil ehliyeti girilmemiş.') },
}

export const LEVEL_TEXT: Record<TravelFigures['level'], string> = { none: '—', green: t('Yolunda'), amber: t('Sınırda'), red: t('Aşıldı') }

const CODES =
  'AD AE AF AG AL AM AO AR AT AU AZ BA BB BD BE BF BG BH BI BJ BN BO BR BS BT BW BY BZ CA CD CF CG CH CI CL CM CN CO CR CU CV CY CZ DE DJ DK DM DO DZ EC EE EG ER ES ET FI FJ FR GA GB GD GE GH GM GN GQ GR GT GW GY HK HN HR HT HU ID IE IL IN IQ IR IS IT JM JO JP KE KG KH KI KM KN KP KR KW KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MG MH MK ML MM MN MO MR MT MU MV MW MX MY MZ NA NE NG NI NL NO NP NR NZ OM PA PE PG PH PK PL PS PT PW PY QA RO RS RU RW SA SB SC SD SE SG SI SK SL SM SN SO SR SS ST SV SY SZ TD TG TH TJ TL TM TN TO TR TT TV TW TZ UA UG US UY UZ VA VC VE VN VU WS XK YE ZA ZM ZW'.split(
    ' ',
  )
const names = new Intl.DisplayNames([lang], { type: 'region' })

export function countryName(code: string): string {
  return names.of(code) ?? code
}

// A visa or residence permit may be valid in the whole Schengen area.
export const SCHENGEN = 'SCHENGEN'

export function areaName(area: string): string {
  return area === SCHENGEN ? t('Schengen bölgesi') : countryName(area)
}

export const COUNTRIES = CODES.map((code) => ({ code, name: countryName(code) })).sort((a, b) => a.name.localeCompare(b.name, lang))

// nights / days between two dates, both ends included for days.
export function dayCount(from: string, to: string): number {
  const n = Math.round((Date.parse(to) - Date.parse(from)) / 86400000) + 1
  return Number.isFinite(n) && n > 0 ? n : 0
}

export function defaultQuantity(kind: TravelKind, from: string, to: string): number {
  const d = Math.max(1, dayCount(from, to))
  if (kind === 'accommodation') return Math.max(1, d - 1)
  return kind === 'per_diem' || kind === 'vehicle' ? d : 1
}

export function tripError(err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'traveller_exists':
        return t('Bu kişi zaten bu seyahatte.')
      case 'trip_in_use':
        return t('Önce seyahati kişiler için iptal edin. Gideri olan seyahat silinemez.')
      case 'trip_not_started':
        return t('Seyahat henüz başlamadı.')
      case 'trip_status':
      case 'trip_closed':
        return t('Seyahatin durumu değişmiş; sayfayı yenileyip tekrar deneyin.')
      case 'billing_closed':
        return t('Bu tarihe kadarki giderler onaylı hakedişle kapandı.')
    }
    switch (err.field) {
      case 'end_date':
        return t('Dönüş, gidişten önce olamaz (en çok bir yıl).')
      case 'user_id':
        return t('Kişi projenin ekibinde olmalı.')
      case 'reason':
        return t('Lütfen gerekçe yazın.')
      case 'costs':
        return t('Giderlerde adet 0’dan büyük, para birimi 3 harfli olmalı.')
      case 'citizenships':
        return t('En çok 10 vatandaşlık girilebilir.')
      case 'valid_until':
        return t('Geçerlilik sonu gerekli ve başlangıçtan önce olamaz.')
      case 'valid_from':
        return t('Vizenin geçerlilik başlangıcını girin.')
      case 'classes':
        return t('Ehliyet sınıfını girin (ör. B, C1).')
      case 'currency':
        return t('Para birimi 3 harfli olmalı (ör. EUR).')
      case 'amount':
        return t('Tutar 0’dan büyük olmalı.')
    }
  }
  return err instanceof Error ? err.message : String(err)
}
