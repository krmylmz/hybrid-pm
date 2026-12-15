// Checks that every t('…') key in src has an English entry in
// src/i18n/en.ts and that en.ts has no unused entries (phase 3 multilingual UI).
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'

const src = new URL('../src/', import.meta.url).pathname
const files = []
const walk = (d) => {
  for (const f of readdirSync(d)) {
    const p = join(d, f)
    if (statSync(p).isDirectory()) walk(p)
    else if (/\.tsx?$/.test(f) && !p.includes('/i18n/')) files.push(p)
  }
}
walk(src)

// A key is the first argument of t(): a single-quoted literal.
const lit = String.raw`'((?:[^'\\\n]|\\.)*)'`
const unq = (s) => JSON.parse('"' + s.replace(/\\'/g, "'").replace(/"/g, '\\"') + '"')
const used = new Map()
let bad = 0
for (const f of files) {
  const text = readFileSync(f, 'utf8')
  for (const m of text.matchAll(new RegExp(String.raw`(?<![\w.])t\(\s*(?:${lit}|([^)\s][^,)]*))`, 'g'))) {
    if (m[1] === undefined) {
      console.error(`${f}: t() needs a string literal key: t(${m[2]}`)
      bad++
      continue
    }
    used.set(unq(m[1]), f)
  }
}
const en = new Map()
for (const m of readFileSync(join(src, 'i18n/en.ts'), 'utf8').matchAll(new RegExp(String.raw`^  ${lit}: ${lit},$`, 'gm'))) en.set(unq(m[1]), unq(m[2]))

for (const [k, f] of used) if (!en.has(k)) { console.error(`missing English for '${k}' (${f})`); bad++ }
for (const k of en.keys()) if (!used.has(k)) { console.error(`unused English entry '${k}'`); bad++ }
const ph = (s) => (s.match(/\{\w+\}/g) ?? []).sort().join()
for (const [k, v] of en) if (ph(k) !== ph(v)) { console.error(`placeholders differ: '${k}' vs '${v}'`); bad++ }
if (bad) process.exit(1)
console.log(`i18n: ${used.size} keys, all translated`)
