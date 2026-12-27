import { useCallback, useEffect, useState } from 'react'
import { can, api, ApiError, type Me } from './api'
import Login from './Login'
import AcceptInvite from './AcceptInvite'
import Projects from './Projects'
import Portfolio from './Portfolio'
import Reports from './Reports'
import HelpPool from './Help'
import ResourceHub from './ResourceHub'
import TeamCalendar from './TeamCalendar'
import ResetPassword from './ResetPassword'
import Settings, { Password } from './Settings'
import { applyTheme, restoreTheme } from './themes'
import MyWork from './MyWork'
import type { MyWorkTab, ProjectTarget } from './nav'
import Notifications from './Notifications'
import { lang, setLang, t } from './i18n'

type Version = { version: string; commit: string }

// Navigation mirrors the requirements doc ("UI ekranları ve kullanım yerleri").
// perm: the screen permission a role needs to see the entry (ADR 0046).
const NAV = [
  { id: 'my-work', label: t('İşlerim'), perm: 'screen.my_work' },
  { id: 'projects', label: t('Projeler'), perm: '' },
  { id: 'portfolio', label: t('Portföy'), perm: 'screen.portfolio' },
  { id: 'calendar', label: t('Takvim'), perm: 'screen.calendar' },
  { id: 'help', label: t('Yardım havuzu'), perm: 'screen.help' },
  { id: 'resources', label: t('Kaynaklar'), perm: 'screen.resources' },
  { id: 'reports', label: t('Raporlar'), perm: 'screen.reports' },
  { id: 'settings', label: t('Ayarlar'), perm: '' },
] as const

restoreTheme()

type NavId = (typeof NAV)[number]['id']

// Token from an e-mailed link: /reset-password#token=...
function linkToken(path: string): string | null {
  if (window.location.pathname !== path) return null
  return new URLSearchParams(window.location.hash.slice(1)).get('token')
}

// adoptLang saves the language used on the sign-in screen on the user,
// so the app and e-mails stay in the language they just signed in with.
function adoptLang(m: Me): Me {
  if (m.user.locale !== lang) void api('PATCH', '/auth/me', { locale: lang }).catch(() => undefined)
  return { ...m, user: { ...m.user, locale: lang } }
}

export default function App() {
  // undefined = still checking the session; null = signed out.
  const [me, setMe] = useState<Me | null | undefined>(undefined)
  const [resetToken, setResetToken] = useState(() => linkToken('/reset-password'))
  const [inviteToken, setInviteToken] = useState(() => linkToken('/accept-invite'))
  const [notice, setNotice] = useState<string | undefined>(undefined)

  useEffect(() => {
    api<Me>('GET', '/auth/me')
      .then((m) => {
        // An existing session follows the user's saved language.
        if (m.user.locale === 'tr' || m.user.locale === 'en') setLang(m.user.locale)
        setMe(m)
      })
      .catch((e: unknown) => {
        // 503 = server without a database (dev): show the shell without sign-in.
        if (e instanceof ApiError && e.status === 503) setMe({ user: { id: '', email: '', display_name: '', role: '' }, tenant: { id: '', slug: '', name: '', base_currency: '', reporting_currency: '' } })
        else setMe(null)
      })
  }, [])

  useEffect(() => applyTheme(me?.user.theme), [me])

  if (inviteToken)
    return (
      <AcceptInvite
        token={inviteToken}
        onDone={(signedIn) => {
          window.history.replaceState(null, '', '/')
          setInviteToken(null)
          setMe(signedIn && adoptLang(signedIn))
        }}
      />
    )
  if (resetToken)
    return (
      <ResetPassword
        token={resetToken}
        onDone={(text) => {
          // Drop the token from the address bar and history.
          window.history.replaceState(null, '', '/')
          setResetToken(null)
          setNotice(text || undefined)
          setMe(null)
        }}
      />
    )
  if (me === undefined) return null
  if (me === null) return <Login key={notice} onSignedIn={(m) => setMe(adoptLang(m))} notice={notice} />
  // An administrator chose this password: the user picks their own first (ADR 0047).
  if (me.user.must_change_password)
    return (
      <main className="must-change">
        <h2>{t('Yeni parolanızı belirleyin')}</h2>
        <p className="muted">{t('Hesabınızın parolası yönetici tarafından oluşturuldu. Devam etmek için kendi parolanızı seçin.')}</p>
        <Password onDone={() => setMe({ ...me, user: { ...me.user, must_change_password: false } })} />
        <button className="link" onClick={() => api('POST', '/auth/logout', {}).finally(() => setMe(null))}>
          {t('Çıkış yap')}
        </button>
      </main>
    )
  return <Shell me={me} onMe={setMe} onSignedOut={() => setMe(null)} />
}

function Shell({ me, onMe, onSignedOut }: { me: Me; onMe: (me: Me) => void; onSignedOut: () => void }) {
  const [active, setActive] = useState<NavId>('projects')
  const [myTab, setMyTab] = useState<{ tab: MyWorkTab; n: number } | null>(null)
  const [target, setTarget] = useState<(ProjectTarget & { n: number }) | null>(null)
  const [pending, setPending] = useState(0)
  const [hands, setHands] = useState(0)

  // Hands up in the caller's projects: a badge on Yardım havuzu (ADR 0039).
  const loadHands = useCallback(() => {
    if (!me.user.id) return
    api<{ active: number }>('GET', '/help-requests/count')
      .then((r) => setHands(r.active))
      .catch(() => undefined)
  }, [me.user.id])
  useEffect(() => {
    loadHands()
    const timer = window.setInterval(loadHands, 60_000)
    window.addEventListener('hpm:help', loadHands)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener('hpm:help', loadHands)
    }
  }, [loadHands])

  // Time, budget changes and due billings waiting for the caller's approval:
  // a badge on İşlerim (pilot feedback, ADR 0055).
  const loadPending = useCallback(() => {
    if (!me.user.id || !can(me, 'data.write')) return
    const count = (path: string) =>
      api<{ items: unknown[] }>('GET', path)
        .then((r) => r.items.length)
        .catch(() => 0)
    Promise.all(['/time-approvals', '/budget-changes', '/billing-approvals'].map(count))
      .then((n) => setPending(n.reduce((a, b) => a + b, 0)))
      .catch(() => undefined)
  }, [me])
  useEffect(() => {
    loadPending()
    const timer = window.setInterval(loadPending, 60_000)
    return () => window.clearInterval(timer)
  }, [loadPending])
  useEffect(() => {
    const on = (e: Event) => {
      setMyTab((x) => ({ tab: (e as CustomEvent<MyWorkTab>).detail, n: (x?.n ?? 0) + 1 }))
      setActive('my-work')
      loadPending()
    }
    window.addEventListener('hpm:goto', on)
    return () => window.removeEventListener('hpm:goto', on)
  }, [loadPending])
  useEffect(() => {
    const on = (e: Event) => {
      setTarget((x) => ({ ...(e as CustomEvent<ProjectTarget>).detail, n: (x?.n ?? 0) + 1 }))
      setActive('projects')
    }
    window.addEventListener('hpm:project', on)
    return () => window.removeEventListener('hpm:project', on)
  }, [])
  const [version, setVersion] = useState<Version | null>(null)
  const [apiDown, setApiDown] = useState(false)

  useEffect(() => {
    const ctrl = new AbortController()
    fetch('/api/v1/version', { signal: ctrl.signal })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(String(r.status)))))
      .then(setVersion)
      .catch((e: unknown) => {
        if (!(e instanceof DOMException && e.name === 'AbortError')) setApiDown(true)
      })
    return () => ctrl.abort()
  }, [])

  // An API-less dev shell (no user) shows everything.
  // İşlerim also opens for approvers without the screen while something waits for them.
  const nav = NAV.filter((n) => !n.perm || !me.user.id || can(me, n.perm) || (n.id === 'my-work' && pending > 0))
  const current = nav.find((n) => n.id === active) ?? nav.find((n) => n.id === 'projects')!

  return (
    <div className="shell">
      <aside className="sidebar">
        <div className="brand">Hybrid PM</div>
        <nav>
          {nav.map((n) => (
            <button
              key={n.id}
              className={n.id === current.id ? 'nav-item active' : 'nav-item'}
              aria-current={n.id === current.id ? 'page' : undefined}
              onClick={() => {
                setMyTab(null)
                setTarget(null)
                setActive(n.id)
              }}
            >
              {n.label}
              {n.id === 'my-work' && pending > 0 && (
                <span className="badge" title={t('Onayınızı bekleyen {n} kayıt', { n: pending })}>
                  {pending}
                </span>
              )}
              {n.id === 'help' && hands > 0 && (
                <span className="badge" title={t('{n} açık yardım talebi', { n: hands })}>
                  {hands}
                </span>
              )}
            </button>
          ))}
        </nav>
        {me.user.id && (
          <div className="user">
            <span>
              {me.user.display_name} · {me.tenant.name}
            </span>
            <button className="link" onClick={() => api('POST', '/auth/logout', {}).finally(onSignedOut)}>
              {t('Çıkış yap')}
            </button>
          </div>
        )}
        <div className="build">
          {version ? `v${version.version} · ${version.commit.slice(0, 7)}` : apiDown ? t('API erişilemiyor') : '…'}
        </div>
      </aside>
      <main className="content">
        <header className="topbar">
          <h1>{current.label}</h1>
          <div className="topbar-tools">
            {me.user.id && <Notifications />}
            <kbd title={t('Komut paleti (yakında)')}>{t('Ctrl K')}</kbd>
          </div>
        </header>
        {current.id === 'my-work' && me.user.id ? (
          <MyWork key={myTab?.n ?? 0} me={me} initialTab={myTab?.tab} pending={pending} onPendingChanged={loadPending} />
        ) : current.id === 'projects' && me.user.id ? (
          <Projects key={target?.n ?? 0} me={me} initial={target ?? undefined} />
        ) : current.id === 'portfolio' && me.user.id ? (
          <Portfolio me={me} />
        ) : current.id === 'calendar' && me.user.id ? (
          <TeamCalendar />
        ) : current.id === 'resources' && me.user.id ? (
          <ResourceHub me={me} />
        ) : current.id === 'help' && me.user.id ? (
          <HelpPool onCount={loadHands} />
        ) : current.id === 'reports' && me.user.id ? (
          <Reports me={me} />
        ) : current.id === 'settings' && me.user.id ? (
          <Settings me={me} onMe={onMe} />
        ) : (
          <section className="placeholder">
            <p>{t('Bu ekran henüz geliştirilmedi. Kapsam ve öncelik için gereksinim dokümanına bakın.')}</p>
          </section>
        )}
      </main>
    </div>
  )
}
