// Checks the texts of the web app (ADR 0033, 0056):
// 1. every t('…') key has an English entry in src/i18n/en.ts, no entry is
//    unused and placeholders match;
// 2. no text on screen skips t(): words in JSX, in title / placeholder /
//    label attributes, in lists of labels, or with Turkish letters anywhere.
// Server messages have their own check: go test ./internal/servertext.
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { parseAst } from 'vite'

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

let bad = 0
const fail = (msg) => {
  console.error(msg)
  bad++
}

// Texts that are the same in every language, or not texts at all.
const SAME = new Set(['Hybrid PM', 'acme', 'Türkçe', 'English', 'tr', 'en'])
const TEXT_ATTRS = new Set(['title', 'placeholder', 'aria-label', 'label', 'alt'])
// Object keys that hold codes, not labels.
const CODE_KEYS = new Set(['id', 'key', 'value', 'kind', 'type', 'accept', 'field', 'group', 'perm', 'icon', 'color', 'className'])
const turkish = /[çğıöşüÇĞİÖŞÜ]/
const word = /\p{L}{2}/u

const used = new Map()
const isT = (n) => n?.type === 'CallExpression' && n.callee.type === 'Identifier' && n.callee.name === 't'
const str = (n) => (n?.type === 'Literal' && typeof n.value === 'string' ? n.value : n?.type === 'TemplateLiteral' ? n.quasis.map((q) => q.value.cooked).join('') : null)
// A plain word that should have gone through t().
const plain = (n) => {
  const s = str(n)
  return s !== null && word.test(s) && !SAME.has(s) ? s : null
}
// The strings an expression can show: 'a', x ?? 'a', c ? 'a' : 'b'.
const shown = (n) => {
  if (n?.type === 'LogicalExpression') return n.operator === '&&' ? shown(n.right) : [...shown(n.left), ...shown(n.right)]
  if (n?.type === 'ConditionalExpression') return [...shown(n.consequent), ...shown(n.alternate)]
  return n ? [n] : []
}

for (const f of files) {
  const text = readFileSync(f, 'utf8')
  const name = f.slice(src.length)
  const at = (n) => `src/${name}:${text.slice(0, n.start).split('\n').length}`
  const skip = (n, s) => fail(`${at(n)}: '${s.trim().slice(0, 80)}' does not go through t()`)
  const seen = new Set()
  const report = (n, s) => {
    if (seen.has(n)) return
    seen.add(n)
    skip(n, s)
  }
  const visit = (n) => {
    if (!n || typeof n !== 'object') return
    if (Array.isArray(n)) return n.forEach(visit)
    if (n.type === 'ImportDeclaration') return
    if (isT(n)) {
      const k = n.arguments[0]
      if (k?.type !== 'Literal' || typeof k.value !== 'string') fail(`${at(n)}: t() needs a string literal key`)
      else used.set(k.value, at(n))
      n.arguments.slice(1).forEach(visit)
      return
    }
    if (n.type === 'JSXText' && word.test(n.value) && !SAME.has(n.value.trim())) report(n, n.value)
    if (n.type === 'JSXAttribute' && TEXT_ATTRS.has(n.name.name)) {
      for (const v of shown(n.value?.type === 'JSXExpressionContainer' ? n.value.expression : n.value)) if (v.type === 'Literal' && plain(v)) report(v, plain(v))
    }
    if (n.type === 'JSXElement' && ['style', 'code'].includes(n.openingElement.name.name)) return
    if (n.type === 'JSXElement' || n.type === 'JSXFragment') {
      for (const c of n.children) if (c.type === 'JSXExpressionContainer') for (const v of shown(c.expression)) if (plain(v)) report(v, plain(v))
    }
    // One label of a list is translated, its neighbour is not.
    if (n.type === 'ObjectExpression') {
      const vals = n.properties.filter((p) => p.type === 'Property' && p.key.type !== 'PrivateIdentifier')
      if (vals.length > 1 && vals.every((p) => isT(p.value) || str(p.value) !== null) && vals.some((p) => isT(p.value))) {
        for (const p of vals) if (!CODE_KEYS.has(p.key.name) && plain(p.value)) report(p.value, plain(p.value))
      }
    }
    if ((n.type === 'ConditionalExpression' || n.type === 'LogicalExpression') && shown(n).some(isT)) {
      for (const v of shown(n)) if (plain(v)) report(v, plain(v))
    }
    const s = str(n)
    if (s !== null && turkish.test(s) && !SAME.has(s)) report(n, s)
    for (const k in n) if (k !== 'type' && typeof n[k] === 'object') visit(n[k])
  }
  visit(parseAst(text, { lang: f.endsWith('x') ? 'tsx' : 'ts' }))
}

const lit = String.raw`'((?:[^'\\\n]|\\.)*)'`
const unq = (s) => JSON.parse('"' + s.replace(/\\'/g, "'").replace(/"/g, '\\"') + '"')
const en = new Map()
for (const m of readFileSync(join(src, 'i18n/en.ts'), 'utf8').matchAll(new RegExp(String.raw`^  ${lit}: ${lit},$`, 'gm'))) {
  if (en.has(unq(m[1]))) fail(`two English entries for '${unq(m[1])}'`)
  en.set(unq(m[1]), unq(m[2]))
}

for (const [k, where] of used) if (!en.has(k)) fail(`${where}: missing English for '${k}'`)
for (const k of en.keys()) if (!used.has(k)) fail(`unused English entry '${k}'`)
const ph = (s) => (s.match(/\{\w+\}/g) ?? []).sort().join()
for (const [k, v] of en) {
  if (ph(k) !== ph(v)) fail(`placeholders differ: '${k}' vs '${v}'`)
  if (turkish.test(v) && !['Türkiye'].includes(v)) fail(`the English of '${k}' has Turkish letters: '${v}'`)
}
if (bad) process.exit(1)
console.log(`i18n: ${used.size} keys, all translated`)
