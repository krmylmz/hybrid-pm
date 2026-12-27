import { useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, type PermissionDef, type RoleDef } from './api'
import { useRoles } from './useRoles'
import { t } from './i18n'

// Roles and permissions (FR-106, FR-107, ADR 0046): every role is the
// organization's own. Add, rename, delete; tick which screens and functions
// each role may use. A change applies to the role's users at once.

const GROUPS: Record<PermissionDef['group'], string> = {
  screens: t('Ekranlar'),
  projects: t('Projeler'),
  people: t('Kişiler ve organizasyon'),
  time: t('Zaman'),
  finance: t('Finans ve raporlar'),
}

const PERM_LABELS: Record<string, [string, string]> = {
  'screen.my_work': [t('İşlerim'), t('İşlerim ekranı: işler, zaman çizelgesi, izinler')],
  'screen.portfolio': [t('Portföy'), t('Çoklu proje Gantt ekranı')],
  'screen.help': [t('Yardım havuzu'), t('Elini kaldıranların havuzu')],
  'screen.calendar': [t('Takvim'), t('Ekip takvimi: kim hangi projede, izinde ya da boş')],
  'screen.resources': [t('Kaynaklar'), t('Kaynaklar, kapasite ve takvim tanımları ekranı')],
  'screen.reports': [t('Raporlar'), t('Proje durumu, efor ve kaynak raporları')],
  'data.write': [t('Veri değiştirme'), t('Kapalıysa her yerde salt okunur')],
  'project.create': [t('Proje oluşturma'), t('Yeni proje açabilir')],
  'project.all': [t('Tüm projeler'), t('Üye olmadan tüm projeleri görür ve yönetir')],
  'tab.budget': [t('Bütçe sekmesi'), t('Projelerde bütçeyi görür')],
  'tab.travel': [t('Seyahat sekmesi'), t('Projelerde seyahatleri ve seyahat bütçesini görür')],
  'travel.documents': [t('Seyahat belgelerini gör'), t('Herkesin vatandaşlık, pasaport, vize ve ehliyet bilgilerini görür (kişisel veri)')],
  'tab.costs': [t('Maliyet sekmeleri'), t('Maliyet ve kazanılmış değer sekmeleri')],
  'tab.billing': [t('Hakediş sekmesi'), t('Yönettiği projelerde hakedişi görür')],
  'users.view': [t('Kullanıcı listesi'), t('Ekip ve seçicilerde kullanıcıları görür')],
  'users.manage': [t('Kullanıcı yönetimi'), t('Davet, rol, parola, engelleme')],
  'roles.manage': [t('Rol yönetimi'), t('Bu ekran: roller ve yetkiler')],
  'tokens.all': [t('Tüm API token\'ları'), t('Herkesin token\'ları ve servis hesapları')],
  'resources.manage': [t('Kaynak ve ücret kartları'), t('Kaynakları ve saat ücretlerini yönetir')],
  'calendars.manage': [t('Takvim ve izin yönetimi'), t('Çalışma takvimleri, herkesin izinleri')],
  'portfolios.manage': [t('Portföy tanımlama'), t('Portföy ve programları, yöneticilerini tanımlar')],
  'approvals.manage': [t('Onay kuralları'), t('Hangi onayı kimin vereceğini kurum ve proje için belirler')],
  'fx.manage': [t('Döviz kurları ve harcırah'), t('Kur ve harcırah tutarı girer, siler')],
  'time.log': [t('Zaman girişi'), t('Kendi zamanını girer ve onaya gönderir')],
  'time.approve_all': [t('Tüm zaman onayları'), t('Her projede zaman onaylar')],
  'time.self_approve': [t('Kendi zamanını onaylama'), t('Kendi kayıtlarını onaylayabilir')],
  'overtime.approve': [t('Fazla mesai onayı'), t('Her projede fazla mesaiyi onaylar')],
  'period.close': [t('Ay kapanışı'), t('Ayı kurum ya da proje için kapatır, zaman politikasını düzenler')],
  'period.reopen': [t('Kapalı ayı açma'), t('Kapanmış ayı gerekçeyle yeniden açar')],
  'billing.approve': [t('Hakediş onayı'), t('Her projede hakedişi onaylar ve dönemi kilitler')],
  'budget.approve': [t('Bütçe onayı'), t('Her projede bütçe tanımlama, artırma ve azaltmayı onaylar')],
  'billing.templates': [t('Hakediş şablonları'), t('Hakediş planı şablonlarını yönetir')],
  'reports.all': [t('Tüm efor ve kapasite'), t('Raporlarda ve kapasitede herkesi görür')],
}

export default function Roles() {
  const [roles, reload] = useRoles()
  const [catalog, setCatalog] = useState<PermissionDef[]>([])
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [form, setForm] = useState({ name: '', copy: '' })
  const [renaming, setRenaming] = useState<{ key: string; name: string } | null>(null)
  const [deleting, setDeleting] = useState<{ key: string; moveTo: string } | null>(null)
  const [busy, setBusy] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: PermissionDef[] }>('GET', '/permissions')
      .then((r) => setCatalog(r.items))
      .catch(() => setCatalog([]))
  }, [])

  const explain = (err: unknown) => {
    if (err instanceof ApiError && err.code === 'last_admin') return t('En az bir aktif kullanıcının rolü kullanıcıları ve rolleri yönetebilmeli; bu değişiklik buna engel oluyor.')
    if (err instanceof ApiError && err.code === 'role_taken') return t('Bu adla bir rol zaten var.')
    if (err instanceof ApiError && err.code === 'role_in_use') return t('Bu rolde kullanıcılar var: önce taşınacakları rolü seçin.')
    return err instanceof Error ? err.message : String(err)
  }

  async function run(fn: () => Promise<unknown>, done?: string) {
    setMsg(null)
    try {
      await fn()
      if (done) setMsg({ ok: true, text: done })
      reload()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
      reload()
    }
  }

  function toggle(r: RoleDef, key: string) {
    const permissions = r.permissions.includes(key) ? r.permissions.filter((p) => p !== key) : [...r.permissions, key]
    setBusy(r.key + key)
    void run(() => api('PATCH', `/roles/${r.key}`, { permissions })).finally(() => setBusy(null))
  }

  function create(e: FormEvent) {
    e.preventDefault()
    const from = roles.find((r) => r.key === form.copy)
    void run(() => api('POST', '/roles', { name: form.name, permissions: from?.permissions ?? [] }), t('"{name}" rolü eklendi.', { name: form.name })).then(() => setForm({ name: '', copy: '' }))
  }

  const groups = Object.keys(GROUPS) as PermissionDef['group'][]
  return (
    <div className="settings-panel roles-panel">
      <form className="inline-form" onSubmit={create}>
        <input aria-label={t('Yeni rol adı')} placeholder={t('Yeni rol adı (ör. Saha mühendisi)')} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required maxLength={100} />
        <select aria-label={t('Yetkileri kopyala')} value={form.copy} onChange={(e) => setForm({ ...form, copy: e.target.value })}>
          <option value="">{t('Boş yetkilerle başla')}</option>
          {roles.map((r) => (
            <option key={r.key} value={r.key}>
              {t('{name} rolünden kopyala', { name: r.name })}
            </option>
          ))}
        </select>
        <button className="primary">{t('Rol ekle')}</button>
      </form>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {deleting && (
        <div className="tp-confirm" role="alertdialog" aria-label={t('Rolü sil')}>
          {(() => {
            const r = roles.find((x) => x.key === deleting.key)
            if (!r) return null
            const others = roles.filter((x) => x.key !== r.key)
            return (
              <>
                <p>
                  {r.users > 0
                    ? t('"{name}" rolündeki {n} kullanıcı seçtiğiniz role taşınacak, sonra rol silinecek.', { name: r.name, n: r.users })
                    : t('"{name}" rolü silinecek.', { name: r.name })}
                </p>
                {r.users > 0 && (
                  <select aria-label={t('Taşınacak rol')} value={deleting.moveTo} onChange={(e) => setDeleting({ ...deleting, moveTo: e.target.value })}>
                    <option value="">{t('Rol seçin')}</option>
                    {others.map((x) => (
                      <option key={x.key} value={x.key}>
                        {x.name}
                      </option>
                    ))}
                  </select>
                )}
                <button
                  className="primary danger"
                  disabled={r.users > 0 && !deleting.moveTo}
                  onClick={() => void run(() => api('DELETE', `/roles/${r.key}${deleting.moveTo ? `?move_to=${encodeURIComponent(deleting.moveTo)}` : ''}`), t('"{name}" rolü silindi.', { name: r.name })).then(() => setDeleting(null))}
                >
                  {t('Sil')}
                </button>
                <button onClick={() => setDeleting(null)}>{t('Vazgeç')}</button>
              </>
            )
          })()}
        </div>
      )}
      <div className="roles-scroll">
        <table className="grid roles-matrix">
          <thead>
            <tr>
              <th className="perm-col">{t('Yetki')}</th>
              {roles.map((r) => (
                <th key={r.key} className="role-col">
                  {renaming?.key === r.key ? (
                    <form
                      onSubmit={(e) => {
                        e.preventDefault()
                        void run(() => api('PATCH', `/roles/${r.key}`, { name: renaming.name })).then(() => setRenaming(null))
                      }}
                    >
                      <input aria-label={t('Rol adı')} value={renaming.name} onChange={(e) => setRenaming({ ...renaming, name: e.target.value })} autoFocus maxLength={100} onBlur={() => setRenaming(null)} onKeyDown={(e) => e.key === 'Escape' && setRenaming(null)} />
                    </form>
                  ) : (
                    <button className="link role-name" title={t('Yeniden adlandır')} onClick={() => setRenaming({ key: r.key, name: r.name })}>
                      {r.name}
                    </button>
                  )}
                  <div className="muted small">
                    {t('{n} kullanıcı', { n: r.users })} ·{' '}
                    <button className="link danger" onClick={() => setDeleting({ key: r.key, moveTo: '' })}>
                      {t('Sil')}
                    </button>
                  </div>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {groups.map((g) => (
              <RoleGroup key={g} title={GROUPS[g]} perms={catalog.filter((c) => c.group === g)} roles={roles} busy={busy} onToggle={toggle} />
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

function RoleGroup({ title, perms, roles, busy, onToggle }: { title: string; perms: PermissionDef[]; roles: RoleDef[]; busy: string | null; onToggle: (r: RoleDef, key: string) => void }) {
  if (perms.length === 0) return null
  return (
    <>
      <tr className="group-row">
        <th colSpan={roles.length + 1}>{title}</th>
      </tr>
      {perms.map((p) => {
        const [label, hint] = PERM_LABELS[p.key] ?? [p.key, '']
        return (
          <tr key={p.key}>
            <td className="perm-col">
              <div>{label}</div>
              <div className="muted small">{hint}</div>
            </td>
            {roles.map((r) => (
              <td key={r.key} className="role-col center">
                <input type="checkbox" aria-label={`${r.name}: ${label}`} checked={r.permissions.includes(p.key)} disabled={busy === r.key + p.key} onChange={() => onToggle(r, p.key)} />
              </td>
            ))}
          </tr>
        )
      })}
    </>
  )
}
