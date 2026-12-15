import { useLayoutEffect, useRef, useState, type InputHTMLAttributes } from 'react'
import { decimalSep, fixed, groupSep, locale, parseNum } from './i18n'

// NumberInput is a text box with a number mask (pilot feedback): thousands
// are grouped while typing and the value is shown with `decimals` decimals
// once the box loses focus ("1.234.567,50" in Turkish, "1,234,567.50" in
// English). value / onChange carry the plain form ("1234567.5", '' = empty)
// so callers keep sending numbers to the API.
type Props = Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange' | 'type' | 'defaultValue'> & {
  value: string
  onChange: (plain: string) => void
  decimals?: number
}

// mask groups the integer part of what was typed, keeps at most `decimals`
// decimals and returns the text plus the plain number string.
function mask(text: string, decimals: number): { text: string; plain: string } {
  let s = text.replace(/[\s  ]/g, '')
  // Turkish users often type '.' for decimals: a trailing '.' when there is
  // no decimal mark yet becomes the decimal mark.
  if (decimalSep !== '.' && s.endsWith('.') && !s.includes(decimalSep)) s = s.slice(0, -1) + decimalSep
  const neg = s.startsWith('-')
  const at = decimals > 0 ? s.indexOf(decimalSep) : -1
  const intDigits = (at >= 0 ? s.slice(0, at) : s).replace(/\D/g, '').replace(/^0+(?=\d)/, '')
  const fracDigits = at >= 0 ? s.slice(at + 1).replace(/\D/g, '').slice(0, decimals) : ''
  const grouped = intDigits.replace(/\B(?=(\d{3})+(?!\d))/g, groupSep)
  const out = `${neg ? '-' : ''}${grouped}${at >= 0 ? decimalSep + fracDigits : ''}`
  const plain = intDigits === '' && fracDigits === '' ? '' : `${neg ? '-' : ''}${intDigits || '0'}${fracDigits ? '.' + fracDigits : ''}`
  return { text: out, plain }
}

function show(value: string, decimals: number): string {
  if (value === '') return ''
  const v = parseNum(value)
  if (v === null || Number.isNaN(v)) return value
  // Money shows exactly two decimals; longer ones (FX rates) drop trailing zeros.
  return decimals <= 2 ? fixed(v, decimals) : v.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: decimals })
}

export default function NumberInput({ value, onChange, decimals = 2, onFocus, onBlur, ...rest }: Props) {
  const [editing, setEditing] = useState<string | null>(null)
  const ref = useRef<HTMLInputElement>(null)
  const caret = useRef<number | null>(null)

  // Keep the caret after the same number of digits once separators move.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el || caret.current === null || editing === null) return
    let seen = 0
    let pos = editing.length
    for (let i = 0; i < editing.length; i++) {
      if (seen === caret.current) {
        pos = i
        break
      }
      if (/[\d]/.test(editing[i]) || editing[i] === decimalSep) seen++
    }
    el.setSelectionRange(pos, pos)
    caret.current = null
  }, [editing])

  return (
    <input
      {...rest}
      ref={ref}
      type="text"
      inputMode="decimal"
      value={editing ?? show(value, decimals)}
      onFocus={(e) => {
        setEditing(show(value, decimals))
        onFocus?.(e)
      }}
      onChange={(e) => {
        const typed = e.target.value
        const at = e.target.selectionStart ?? typed.length
        // Digits (and the decimal mark) before the caret; at the end = stay at the end.
        caret.current = at >= typed.length ? Infinity : typed.slice(0, at).replace(/[^\d.,]/g, '').split(groupSep).join('').length
        const m = mask(typed, decimals)
        setEditing(m.text)
        onChange(m.plain)
      }}
      onBlur={(e) => {
        setEditing(null)
        onBlur?.(e)
      }}
    />
  )
}
