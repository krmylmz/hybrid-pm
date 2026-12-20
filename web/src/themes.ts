import { t } from './i18n'

// Colour themes (RAYS 2026-12-20): saved on the user (PATCH /auth/me
// {theme}) and on <html data-theme>; the palettes live in index.css.
export const THEMES = [
  { id: 'light', label: t('Açık renk'), colors: ['#f6f7f9', '#ffffff', '#2f6fed'] },
  { id: 'dark', label: t('Koyu'), colors: ['#181b20', '#111317', '#6c9bff'] },
  { id: 'ocean', label: t('Okyanus'), colors: ['#11263a', '#0d1b2a', '#2ec4d6'] },
  { id: 'forest', label: t('Orman'), colors: ['#eef4ea', '#fbfdf9', '#2f8a4f'] },
  { id: 'sunset', label: t('Gün batımı'), colors: ['#fbefe4', '#fffaf5', '#d9622b'] },
] as const

const KEY = 'hpm.theme'

// applyTheme sets the theme on the page and remembers it for the sign-in screen.
export function applyTheme(theme: string | undefined) {
  if (!theme || !THEMES.some((x) => x.id === theme)) return
  document.documentElement.dataset.theme = theme
  try {
    localStorage.setItem(KEY, theme)
  } catch {
    // storage blocked
  }
}

// The last theme used in this browser, so the page does not flash before /auth/me answers.
export function restoreTheme() {
  try {
    const v = localStorage.getItem(KEY)
    if (v) applyTheme(v)
  } catch {
    // storage blocked
  }
}

