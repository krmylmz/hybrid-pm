import en from './en'

// UI language (phase 3 multilingual UI). Turkish text is the key: t('Kaydet') returns the
// English entry when the language is English, else the key itself, so a
// missing entry shows Turkish rather than nothing. `npm run i18n` lists keys
// without an English entry. Placeholders: t('{n} iş', { n: 3 }).

export type Lang = 'tr' | 'en'

const KEY = 'hpm_lang'

function initial(): Lang {
  try {
    const s = localStorage.getItem(KEY)
    if (s === 'tr' || s === 'en') return s
  } catch {
    // storage blocked: fall through to the browser language
  }
  return typeof navigator !== 'undefined' && !navigator.language.toLowerCase().startsWith('tr') ? 'en' : 'tr'
}

export const lang: Lang = initial()

// locale is for number and date formatting (toLocaleString).
export const locale = lang === 'en' ? 'en-GB' : 'tr-TR'

if (typeof document !== 'undefined') document.documentElement.lang = lang

const dict: Record<string, string> = lang === 'en' ? en : {}

export function t(key: string, vars?: Record<string, string | number | null | undefined>): string {
  let s = dict[key] ?? key
  if (vars) s = s.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k] ?? '') : m))
  return s
}

// setLang stores the choice and reloads, so module-level labels follow.
export function setLang(l: Lang) {
  if (l === lang) return
  try {
    localStorage.setItem(KEY, l)
  } catch {
    return
  }
  window.location.reload()
}

// pct writes a percentage the local way: "%40" in Turkish, "40%" in English.
export function pct(v: number | string): string {
  return lang === 'en' ? `${v}%` : `%${v}`
}

// Board columns the server creates by default carry Turkish names; show the
// English ones when the language is English. Renamed columns stay as typed.
const DEFAULT_COLUMNS: Record<string, string> = { 'Yapılacak': 'To do', 'Devam ediyor': 'In progress', 'İncelemede': 'In review', 'Tamamlandı': 'Done' }

export function colName(name: string): string {
  return lang === 'en' ? (DEFAULT_COLUMNS[name] ?? name) : name
}

// dmy writes an ISO date (YYYY-MM-DD) as 15.01.2027 (Turkish) or 15/01/2027.
export function dmy(iso: string | null): string {
  if (!iso) return '—'
  const sep = lang === 'en' ? '/' : '.'
  return `${iso.slice(8, 10)}${sep}${iso.slice(5, 7)}${sep}${iso.slice(0, 4)}`
}
