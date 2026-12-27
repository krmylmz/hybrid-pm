import data from './server.json'
import { dmy, lang, locale, num, pct } from './index'

// Server texts (ADR 0056): the API answers in English; errors and warnings
// are worded here in the reader's language. server.json holds, for every
// message the server can send, the Turkish text or [Turkish, English] when
// the raw message is too technical to show. `go test ./internal/servertext`
// fails when a message is missing. {1} is a value (dates, percentages and
// numbers are formatted), {@1} a status code, {*1} a nested server message.

type Entry = string | string[]
const messages: Record<string, Entry> = data.messages
const fields: Record<string, Entry> = data.fields

const own = (key: string, e: Entry) => (typeof e === 'string' ? (lang === 'en' ? key : e) : e[lang === 'en' ? 1 : 0])

const CODES: Record<string, string> =
  lang === 'en'
    ? { draft: 'draft', submitted: 'submitted', approved: 'approved', rejected: 'rejected', pending: 'awaiting answer', accepted: 'accepted', active: 'active', done: 'completed', cancelled: 'cancelled' }
    : { draft: 'taslak', submitted: 'onayda', approved: 'onaylı', rejected: 'reddedildi', pending: 'yanıt bekliyor', accepted: 'onaylandı', active: 'aktif', done: 'tamamlandı', cancelled: 'iptal' }

type Pattern = { key: string; re: RegExp; entry: Entry }
let patterns: Pattern[] | null = null

// Templates with values, the most specific (longest fixed text) first.
function compiled(): Pattern[] {
  patterns ??= Object.entries(messages)
    .filter(([k]) => k.includes('{'))
    .map(([key, entry]) => ({ key, entry, re: new RegExp(`^${key.replace(/[.*+?^$|()[\]\\]/g, '\\$&').replace(/\{\d\}/g, '([^]+?)')}$`) }))
    .sort((a, b) => b.key.replace(/\{\d\}/g, '').length - a.key.replace(/\{\d\}/g, '').length)
  return patterns
}

function value(v: string): string {
  if (/^\d{4}-\d{2}-\d{2}$/.test(v)) return dmy(v)
  if (/^\d{4}-\d{2}$/.test(v)) return new Date(`${v}-01T00:00:00Z`).toLocaleDateString(locale, { month: 'long', year: 'numeric', timeZone: 'UTC' })
  if (/^\d+(\.\d+)?%$/.test(v)) return pct(num(Number(v.slice(0, -1))))
  if (/^\d+\.\d+$/.test(v)) return num(Number(v))
  return v.replace(/^([A-Z]{3})->([A-Z]{3})$/, '$1→$2')
}

function find(msg: string): string | null {
  const exact = messages[msg]
  if (exact !== undefined && !msg.includes('{')) return own(msg, exact)
  for (const p of compiled()) {
    const m = p.re.exec(msg)
    if (m) return own(p.key, p.entry).replace(/\{([*@]?)(\d)\}/g, (_, kind: string, i: string) => (kind === '*' ? (find(m[Number(i)]) ?? m[Number(i)]) : kind === '@' ? (CODES[m[Number(i)]] ?? m[Number(i)]) : value(m[Number(i)])))
  }
  return null
}

// fieldLabel names an input: "costs", "lines[2].percent" → the last part.
export function fieldLabel(field: string | undefined): string | null {
  const name = field?.split('.').pop()?.replace(/\[\d+\]$/, '') ?? ''
  const e = fields[name]
  return e === undefined ? null : own(name, e)
}

const upper = (s: string) => s.charAt(0).toLocaleUpperCase(locale) + s.slice(1)

// serverText words one message; an unknown one is shown as sent. With a
// field the answer reads "Bitiş: başlangıçtan önce olamaz".
export function serverText(msg: string, field?: string): string {
  let text = find(msg)
  if (text === null) {
    // "field: message" and "item name: message"
    const m = /^([^:]+): ([^]+)$/.exec(msg)
    const inner = m && find(m[2])
    if (m && inner) return `${fieldLabel(m[1]) ?? m[1]}: ${inner}`
    text = msg
  }
  const label = fieldLabel(field)
  return label ? `${label}: ${text}` : upper(text)
}

// worded translates every "warnings" list of an answer in place.
export function worded(key: string, v: unknown): unknown {
  return key === 'warnings' && Array.isArray(v) ? v.map((x: unknown) => (typeof x === 'string' ? serverText(x) : x)) : v
}

// Names that the server gives a new organization (roles, board columns,
// the billing template, built-in holidays) are Turkish data; show the
// English ones when the language is English. Renamed ones stay as typed.
const BUILTIN: Record<string, string> = {
  'Yönetici': 'Admin', 'Proje yöneticisi': 'Project manager', 'Üye': 'Member', 'İzleyici': 'Viewer', 'Misafir': 'Guest',
  'Avans / Ara %70 / Final': 'Advance / Progress 70% / Final',
  'Avans sözleşme başında, ara hakediş dönem ortasında, final kullanım kontrolü ve kapanışla.': 'Advance at contract start, progress billing mid-period, final with acceptance and closing.',
  'Avans': 'Advance', 'Ara hakediş': 'Progress billing', 'Final (kullanım kontrolü ve kapanış)': 'Final (acceptance and closing)',
  'Yılbaşı': 'New Year\'s Day', 'Ulusal Egemenlik ve Çocuk Bayramı': 'National Sovereignty and Children\'s Day', 'Emek ve Dayanışma Günü': 'Labour and Solidarity Day',
  'Atatürk\'ü Anma, Gençlik ve Spor Bayramı': 'Commemoration of Atatürk, Youth and Sports Day', 'Demokrasi ve Millî Birlik Günü': 'Democracy and National Unity Day',
  'Zafer Bayramı': 'Victory Day', 'Cumhuriyet Bayramı': 'Republic Day',
}
const KOREAN: Record<string, string> = {
  'New Year\'s Day': 'Yılbaşı', 'Independence Movement Day': 'Bağımsızlık Hareketi Günü', 'Children\'s Day': 'Çocuk Bayramı', 'Memorial Day': 'Anma Günü',
  'Liberation Day': 'Kurtuluş Günü', 'National Foundation Day': 'Ulusal Kuruluş Günü', 'Hangul Day': 'Hangul Günü', 'Christmas Day': 'Noel',
}
const builtins = lang === 'en' ? BUILTIN : KOREAN

export function builtin(name: string): string
export function builtin(name: string | null | undefined): string | null | undefined
export function builtin(name: string | null | undefined) {
  return name ? (builtins[name] ?? name) : name
}
