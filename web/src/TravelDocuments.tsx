import { useEffect, useState } from 'react'
import { api, type TravelDocument, type TravelDocuments } from './api'
import { t, dmy } from './i18n'
import { COUNTRIES, DOC_KIND, SCHENGEN, areaName, countryName, tripError } from './travelText'

// Travel documents (ADR 0053): citizenship, passport, visas and driving
// licence. The person edits their own (İşlerim > Seyahatlerim); roles with
// travel.documents read them (Kaynaklar). No numbers, no scans.

const KINDS: TravelDocument['kind'][] = ['passport', 'visa', 'residence', 'licence']

function details(d: TravelDocument): string {
  return [
    d.visa_type,
    d.entries === 'single' ? t('Tek giriş') : d.entries === 'multiple' ? t('Çok giriş') : null,
    d.classes.join(', '),
    d.international ? t('Uluslararası ehliyet') : null,
  ]
    .filter(Boolean)
    .join(' · ')
}

function DocumentsTable({ d, empty }: { d: TravelDocuments; empty: string }) {
  if (d.citizenships.length === 0 && d.documents.length === 0) return <p className="muted">{empty}</p>
  return (
    <>
      <p>
        <span className="muted">{t('Vatandaşlık')}:</span> {d.citizenships.map(countryName).join(', ') || '—'}
      </p>
      {d.documents.length > 0 && (
        <div className="table-scroll">
          <table className="grid">
            <thead>
              <tr>
                <th>{t('Belge')}</th>
                <th>{t('Veren ülke / geçerli olduğu yer')}</th>
                <th>{t('Geçerlilik başlangıcı')}</th>
                <th>{t('Geçerlilik sonu')}</th>
                <th>{t('Ayrıntı')}</th>
              </tr>
            </thead>
            <tbody>
              {d.documents.map((x, i) => (
                <tr key={i}>
                  <td>{DOC_KIND[x.kind]}</td>
                  <td>{areaName(x.area)}</td>
                  <td>{x.valid_from ? dmy(x.valid_from) : '—'}</td>
                  <td>{x.valid_until ? dmy(x.valid_until) : '—'}</td>
                  <td>{details(x)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}

export function UserDocuments({ userId }: { userId: string }) {
  const [d, setD] = useState<TravelDocuments | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    api<TravelDocuments>('GET', `/users/${userId}/travel-documents`)
      .then(setD)
      .catch((e: unknown) => setError(tripError(e)))
  }, [userId])
  if (error) return <p className="error">{error}</p>
  return d ? <DocumentsTable d={d} empty={t('Belge girilmemiş.')} /> : <p className="muted">{t('Yükleniyor…')}</p>
}

// The form keeps licence classes as typed text.
type Row = Omit<TravelDocument, 'classes'> & { classes: string }
type Form = { citizenships: string[]; rows: Row[] }

const blank = (kind: Row['kind'], area: string): Row => ({ kind, area, valid_from: null, valid_until: null, visa_type: null, entries: kind === 'visa' ? 'multiple' : null, classes: '', international: false })

export function MyDocuments({ onSaved }: { onSaved: () => void }) {
  const [d, setD] = useState<TravelDocuments | null>(null)
  const [form, setForm] = useState<Form | null>(null)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<TravelDocuments>('GET', '/my-travel-documents')
      .then(setD)
      .catch((e: unknown) => setError(tripError(e)))
  }, [])

  async function save(f: Form) {
    setError(null)
    try {
      const documents = f.rows.map((r) => ({ ...r, visa_type: r.visa_type || null, classes: r.classes.toUpperCase().split(/[\s,;]+/).filter(Boolean) }))
      setD(await api<TravelDocuments>('PUT', '/my-travel-documents', { citizenships: f.citizenships, documents }))
      setForm(null)
      setSaved(true)
      onSaved()
    } catch (err) {
      setError(tripError(err))
    }
  }

  function set(i: number, patch: Partial<Row>) {
    if (form) setForm({ ...form, rows: form.rows.map((r, j) => (j === i ? { ...r, ...patch } : r)) })
  }

  return (
    <section>
      <div className="docs-head">
        <h3>{t('Seyahat belgelerim')}</h3>
        {d && !form && (
          <button
            className="chip"
            onClick={() => {
              setSaved(false)
              setForm({ citizenships: d.citizenships, rows: d.documents.map((x) => ({ ...x, classes: x.classes.join(', ') })) })
            }}
          >
            {t('Düzenle')}
          </button>
        )}
      </div>
      <p className="muted small">{t('Bu bilgileri yalnızca siz ve “Seyahat belgelerini gör” yetkisi olan roller görür. Proje yöneticisi yalnızca belgelerin seyahate uygun olup olmadığını görür. Belge numarası girmeyin.')}</p>
      {error && <p className="error" role="alert">{error}</p>}
      {saved && !form && <p className="muted" role="status">{t('Belgeleriniz kaydedildi.')}</p>}
      {d && !form && <DocumentsTable d={d} empty={t('Henüz belge girmediniz.')} />}
      {form && (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void save(form)
          }}
        >
          <div className="docs-cit">
            <span className="muted">{t('Vatandaşlık')}:</span>
            {form.citizenships.map((c) => (
              <span key={c} className="tag">
                {countryName(c)}
                <button type="button" aria-label={t('{name}: kaldır', { name: countryName(c) })} onClick={() => setForm({ ...form, citizenships: form.citizenships.filter((x) => x !== c) })}>
                  ×
                </button>
              </span>
            ))}
            <select aria-label={t('Vatandaşlık ekle')} value="" onChange={(e) => setForm({ ...form, citizenships: [...form.citizenships, e.target.value] })}>
              <option value="">{t('Vatandaşlık ekle')}</option>
              {COUNTRIES.filter((c) => !form.citizenships.includes(c.code)).map((c) => (
                <option key={c.code} value={c.code}>
                  {c.name}
                </option>
              ))}
            </select>
          </div>
          {form.rows.length > 0 && (
            <div className="table-scroll">
              <table className="grid docs-form">
                <thead>
                  <tr>
                    <th>{t('Belge')}</th>
                    <th>{t('Veren ülke / geçerli olduğu yer')}</th>
                    <th>{t('Geçerlilik başlangıcı')}</th>
                    <th>{t('Geçerlilik sonu')}</th>
                    <th>{t('Ayrıntı')}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {form.rows.map((r, i) => (
                    <tr key={i}>
                      <td>{DOC_KIND[r.kind]}</td>
                      <td>
                        <select aria-label={t('Veren ülke / geçerli olduğu yer')} value={r.area} onChange={(e) => set(i, { area: e.target.value })}>
                          {(r.kind === 'visa' || r.kind === 'residence') && <option value={SCHENGEN}>{areaName(SCHENGEN)}</option>}
                          {COUNTRIES.map((c) => (
                            <option key={c.code} value={c.code}>
                              {c.name}
                            </option>
                          ))}
                        </select>
                      </td>
                      <td>
                        <input type="date" aria-label={t('Geçerlilik başlangıcı')} required={r.kind === 'visa'} value={r.valid_from ?? ''} onChange={(e) => set(i, { valid_from: e.target.value || null })} />
                      </td>
                      <td>
                        <input type="date" aria-label={t('Geçerlilik sonu')} required={r.kind !== 'licence'} min={r.valid_from ?? undefined} value={r.valid_until ?? ''} onChange={(e) => set(i, { valid_until: e.target.value || null })} />
                      </td>
                      <td>
                        <span className="extra">
                          {(r.kind === 'visa' || r.kind === 'residence') && <input aria-label={t('Vize türü')} placeholder={t('Tür (ör. C, iş)')} size={14} maxLength={60} value={r.visa_type ?? ''} onChange={(e) => set(i, { visa_type: e.target.value })} />}
                          {r.kind === 'visa' && (
                            <select aria-label={t('Giriş hakkı')} value={r.entries ?? ''} onChange={(e) => set(i, { entries: (e.target.value || null) as Row['entries'] })}>
                              <option value="">—</option>
                              <option value="single">{t('Tek giriş')}</option>
                              <option value="multiple">{t('Çok giriş')}</option>
                            </select>
                          )}
                          {r.kind === 'licence' && (
                            <>
                              <input aria-label={t('Ehliyet sınıfları')} required placeholder={t('Sınıf (ör. B, C1)')} size={14} value={r.classes} onChange={(e) => set(i, { classes: e.target.value })} />
                              <label className="trip-check">
                                <input type="checkbox" checked={r.international} onChange={(e) => set(i, { international: e.target.checked })} /> {t('Uluslararası ehliyet')}
                              </label>
                            </>
                          )}
                        </span>
                      </td>
                      <td>
                        <button type="button" className="link" onClick={() => setForm({ ...form, rows: form.rows.filter((_, j) => j !== i) })}>
                          {t('Sil')}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div className="help-actions">
            <select
              aria-label={t('Belge ekle')}
              value=""
              onChange={(e) => {
                const kind = e.target.value as Row['kind']
                setForm({ ...form, rows: [...form.rows, blank(kind, kind === 'visa' ? SCHENGEN : form.citizenships[0] ?? 'TR')] })
              }}
            >
              <option value="">{t('Belge ekle')}</option>
              {KINDS.map((k) => (
                <option key={k} value={k}>
                  {DOC_KIND[k]}
                </option>
              ))}
            </select>
            <button className="primary">{t('Kaydet')}</button>
            <button type="button" className="link" onClick={() => setForm(null)}>
              {t('Vazgeç')}
            </button>
          </div>
        </form>
      )}
    </section>
  )
}
