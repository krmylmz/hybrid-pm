// Excel files made in the browser (FR-807, ADR 0050): what a tab shows, with
// its filters and in the reader's language, as a real .xlsx with typed cells.
// A minimal Office Open XML writer (stored zip, inline strings) like
// internal/export on the server; no npm dependency.

export type CellKind = 'text' | 'int' | 'num' | 'money' | 'pct' | 'date'
export type Column<R> = { label: string; kind?: CellKind; width?: number; value: (r: R) => string | number | null | undefined }
export type Sheet = { name: string; head: { label: string; kind: CellKind; width: number }[]; rows: (string | number | null | undefined)[][] }

// sheet turns rows of any type into a worksheet through its columns.
// Dates are ISO strings (YYYY-MM-DD), percentages are 0..100.
export function sheet<R>(name: string, columns: Column<R>[], rows: R[]): Sheet {
  return {
    name,
    head: columns.map((c) => ({ label: c.label, kind: c.kind ?? 'text', width: c.width ?? (c.kind && c.kind !== 'text' ? 14 : 18) })),
    rows: rows.map((r) => columns.map((c) => c.value(r))),
  }
}

// Cell styles, by index in styles.xml (cellXfs); 1 is the header.
const STYLE: Record<CellKind, number> = { text: 0, int: 2, num: 3, money: 4, pct: 5, date: 6 }

const esc = (s: string) =>
  s
    // Characters XML 1.0 does not allow, then markup.
    // oxlint-disable-next-line no-control-regex
    .replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]/g, '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')

function colName(i: number): string {
  let s = ''
  for (let n = i + 1; n > 0; n = Math.floor((n - 1) / 26)) s = String.fromCharCode(65 + ((n - 1) % 26)) + s
  return s
}

const text = (ref: string, v: string, style: number) => `<c r="${ref}" s="${style}" t="inlineStr"><is><t xml:space="preserve">${esc(v.slice(0, 32767))}</t></is></c>`

function cell(ref: string, v: string | number | null | undefined, kind: CellKind): string {
  if (v === null || v === undefined || v === '') return ''
  if (kind === 'date' && typeof v === 'string' && /^\d{4}-\d{2}-\d{2}/.test(v)) {
    // Excel counts days from 1899-12-30.
    const days = Date.UTC(Number(v.slice(0, 4)), Number(v.slice(5, 7)) - 1, Number(v.slice(8, 10))) / 86_400_000 + 25569
    return `<c r="${ref}" s="${STYLE.date}"><v>${days}</v></c>`
  }
  if (typeof v === 'number') {
    if (!Number.isFinite(v)) return ''
    return `<c r="${ref}" s="${kind === 'text' || kind === 'date' ? STYLE.num : STYLE[kind]}"><v>${kind === 'pct' ? v / 100 : v}</v></c>`
  }
  return text(ref, v, 0)
}

function sheetXML(s: Sheet): string {
  const last = colName(Math.max(0, s.head.length - 1))
  const cols = s.head.map((c, i) => `<col min="${i + 1}" max="${i + 1}" width="${c.width}" customWidth="1"/>`).join('')
  const head = `<row r="1">${s.head.map((c, i) => text(`${colName(i)}1`, c.label, 1)).join('')}</row>`
  const rows = s.rows.map((r, y) => `<row r="${y + 2}">${r.map((v, i) => cell(`${colName(i)}${y + 2}`, v, s.head[i].kind)).join('')}</row>`).join('')
  return (
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
    `<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>` +
    `<cols>${cols}</cols><sheetData>${head}${rows}</sheetData><autoFilter ref="A1:${last}${s.rows.length + 1}"/></worksheet>`
  )
}

const STYLES =
  `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
  `<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
  `<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFE8EFFF"/><bgColor indexed="64"/></patternFill></fill></fills>` +
  `<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
  `<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
  `<cellXfs count="7"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
  `<xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/>` +
  // 1 = 0, 0 = General, 4 = #,##0.00, 9 = 0 %, 14 = the reader's short date
  [1, 0, 4, 9, 14].map((f) => `<xf numFmtId="${f}" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>`).join('') +
  `</cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`

// Sheet names: at most 31 characters, none of []:*?/\ and unique.
function sheetNames(sheets: Sheet[]): string[] {
  const seen = new Set<string>()
  return sheets.map((s, i) => {
    let n = s.name.replace(/[[\]:*?/\\]/g, ' ').replace(/^'+|'+$/g, '').trim().slice(0, 31) || `Sheet${i + 1}`
    for (let k = 2; seen.has(n.toLowerCase()); k++) n = `${n.slice(0, 27)} (${k})`
    seen.add(n.toLowerCase())
    return n
  })
}

const CRC = Uint32Array.from({ length: 256 }, (_, n) => {
  let c = n
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
  return c
})

function crc32(b: Uint8Array): number {
  let c = 0xffffffff
  for (const x of b) c = CRC[(c ^ x) & 0xff] ^ (c >>> 8)
  return (c ^ 0xffffffff) >>> 0
}

// zip packs files without compression.
function zip(files: [string, string][]): Blob {
  const enc = new TextEncoder()
  const body: Uint8Array<ArrayBuffer>[] = []
  const dir: Uint8Array<ArrayBuffer>[] = []
  let at = 0
  const record = (size: number, name: Uint8Array, fill: (v: DataView) => void) => {
    const b = new Uint8Array(size + name.length)
    fill(new DataView(b.buffer))
    b.set(name, size)
    return b
  }
  for (const [path, content] of files) {
    const name = enc.encode(path)
    const data = enc.encode(content)
    const crc = crc32(data)
    // Shared by both headers: version, flags, method, time, date (1980-01-01), crc, sizes, name length.
    const common = (v: DataView, o: number) => {
      v.setUint16(o, 20, true)
      v.setUint16(o + 8, 0x21, true)
      v.setUint32(o + 10, crc, true)
      v.setUint32(o + 14, data.length, true)
      v.setUint32(o + 18, data.length, true)
      v.setUint16(o + 22, name.length, true)
    }
    const local = record(30, name, (v) => {
      v.setUint32(0, 0x04034b50, true)
      common(v, 4)
    })
    const offset = at
    dir.push(
      record(46, name, (v) => {
        v.setUint32(0, 0x02014b50, true)
        v.setUint16(4, 20, true)
        common(v, 6)
        v.setUint32(42, offset, true)
      }),
    )
    body.push(local, data)
    at += local.length + data.length
  }
  const dirSize = dir.reduce((a, b) => a + b.length, 0)
  const end = record(22, new Uint8Array(), (v) => {
    v.setUint32(0, 0x06054b50, true)
    v.setUint16(8, files.length, true)
    v.setUint16(10, files.length, true)
    v.setUint32(12, dirSize, true)
    v.setUint32(16, at, true)
  })
  return new Blob([...body, ...dir, end], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' })
}

export function workbook(sheets: Sheet[]): Blob {
  const names = sheetNames(sheets)
  const rel = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
  const xml = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>'
  const ct = 'application/vnd.openxmlformats-officedocument.spreadsheetml'
  return zip([
    [
      '[Content_Types].xml',
      `${xml}<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="${ct}.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="${ct}.styles+xml"/>${names.map((_, i) => `<Override PartName="/xl/worksheets/sheet${i + 1}.xml" ContentType="${ct}.worksheet+xml"/>`).join('')}</Types>`,
    ],
    ['_rels/.rels', `${xml}<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="${rel}/officeDocument" Target="xl/workbook.xml"/></Relationships>`],
    [
      'xl/workbook.xml',
      `${xml}<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="${rel}"><sheets>${names.map((n, i) => `<sheet name="${esc(n)}" sheetId="${i + 1}" r:id="rId${i + 1}"/>`).join('')}</sheets></workbook>`,
    ],
    [
      'xl/_rels/workbook.xml.rels',
      `${xml}<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${names.map((_, i) => `<Relationship Id="rId${i + 1}" Type="${rel}/worksheet" Target="worksheets/sheet${i + 1}.xml"/>`).join('')}<Relationship Id="rId${names.length + 1}" Type="${rel}/styles" Target="styles.xml"/></Relationships>`,
    ],
    ['xl/styles.xml', STYLES],
    ...sheets.map((s, i): [string, string] => [`xl/worksheets/sheet${i + 1}.xml`, sheetXML(s)]),
  ])
}

export function localToday(): string {
  const d = new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

// download saves the sheets as "<name>-<today>.xlsx".
export function download(name: string, sheets: Sheet[]) {
  const a = document.createElement('a')
  const url = URL.createObjectURL(workbook(sheets))
  a.href = url
  a.download = `${name.replace(/[^\p{L}\p{N}._-]+/gu, '-')}-${localToday()}.xlsx`
  a.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 10_000)
}
