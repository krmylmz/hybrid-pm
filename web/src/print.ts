// Paper geometry for the print layouts (ADR 0050). CSS pixels: 96 per inch.
export type Paper = 'A4' | 'A3'
export type PrintOptions = { paper: Paper; landscape: boolean; title: string; note: string }

export const MM = 96 / 25.4
export const MARGIN_MM = 10
const SIZE: Record<Paper, [number, number]> = { A4: [210, 297], A3: [297, 420] }

// pageSize is the printable area of one page in CSS pixels.
export function pageSize(o: { paper: Paper; landscape: boolean }): { width: number; height: number } {
  const [s, l] = SIZE[o.paper]
  const [w, h] = o.landscape ? [l, s] : [s, l]
  return { width: Math.floor((w - 2 * MARGIN_MM) * MM), height: Math.floor((h - 2 * MARGIN_MM) * MM) }
}
