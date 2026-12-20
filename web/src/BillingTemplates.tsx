import { useState, type FormEvent } from 'react'
import NumberInput from './NumberInput'
import { api, ApiError, type BillingKind } from './api'
import { t, num, pct } from './i18n'
import { placeText, useTemplates, type BillingTemplate } from './templateLines'

// Hakediş templates (ADR 0048): an organization's usual payment terms.
// Each line is a billing: kind, share of the contract and where it falls
// in the contract period (0 % = start, 100 % = end, plus days). Managed
// here (Settings, or from a project's Hakediş tab), applied on that tab.

const KIND: Record<BillingKind, string> = { advance: t('Avans'), progress: t('Ara hakediş'), final: t('Final') }

type Draft = { id: string | null; name: string; description: string; lines: { name: string; kind: BillingKind; percent: string; position: string; offset_days: string }[] }

const blank = (): Draft => ({
  id: null,
  name: '',
  description: '',
  lines: [
    { name: t('Avans'), kind: 'advance', percent: '10', position: '0', offset_days: '0' },
    { name: t('Final'), kind: 'final', percent: '90', position: '100', offset_days: '0' },
  ],
})

const toDraft = (x: BillingTemplate): Draft => ({
  id: x.id,
  name: x.name,
  description: x.description ?? '',
  lines: x.lines.map((l) => ({ name: l.name, kind: l.kind, percent: String(l.percent), position: String(l.position), offset_days: String(l.offset_days) })),
})

export default function BillingTemplates({ canManage, onChanged }: { canManage: boolean; onChanged?: () => void }) {
  const [items, reload] = useTemplates()
  const [draft, setDraft] = useState<Draft | null>(null)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [confirm, setConfirm] = useState<BillingTemplate | null>(null)

  const explain = (err: unknown) => {
    if (err instanceof ApiError && err.code === 'template_taken') return t('Bu adla bir şablon zaten var.')
    if (err instanceof ApiError && err.field === 'lines') return err.message.includes('final') ? t('Bir şablonda en fazla bir final hakediş olabilir.') : t('Satırların oranları toplamı %100’ü aşamaz.')
    if (err instanceof ApiError && err.field?.endsWith('.percent')) return t('Oran 0’dan büyük ve en fazla 100 olmalı.')
    if (err instanceof ApiError && err.field?.endsWith('.position')) return t('Konum 0 (sözleşme başı) ile 100 (sözleşme sonu) arasında olmalı.')
    if (err instanceof ApiError && err.field?.endsWith('.name')) return t('Her satırın bir adı olmalı.')
    return err instanceof Error ? err.message : String(err)
  }

  async function save(e: FormEvent) {
    e.preventDefault()
    if (!draft) return
    setMsg(null)
    const body = {
      name: draft.name,
      description: draft.description,
      lines: draft.lines.map((l) => ({ name: l.name, kind: l.kind, percent: Number(l.percent), position: Number(l.position || 0), offset_days: Math.round(Number(l.offset_days || 0)) })),
    }
    try {
      if (draft.id) await api('PUT', `/billing-templates/${draft.id}`, body)
      else await api('POST', '/billing-templates', body)
      setMsg({ ok: true, text: t('"{name}" şablonu kaydedildi.', { name: draft.name }) })
      setDraft(null)
      reload()
      onChanged?.()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  async function remove(x: BillingTemplate) {
    setMsg(null)
    try {
      await api('DELETE', `/billing-templates/${x.id}`)
      setConfirm(null)
      setMsg({ ok: true, text: t('"{name}" şablonu silindi. Daha önce bu şablonla planlanan hakedişler değişmez.', { name: x.name }) })
      reload()
      onChanged?.()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  const sum = draft ? draft.lines.reduce((s, l) => s + (Number(l.percent) || 0), 0) : 0
  const setLine = (i: number, patch: Partial<Draft['lines'][number]>) => draft && setDraft({ ...draft, lines: draft.lines.map((l, j) => (j === i ? { ...l, ...patch } : l)) })

  return (
    <div className="settings-panel bt-panel">
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {items.length === 0 && <p className="muted">{t('Henüz şablon yok.')}</p>}
      <div className="bt-list">
        {items.map((x) => (
          <article key={x.id} className="bt-card">
            <header>
              <b>{x.name}</b>
              <span className="muted small">{pct(num(x.percent))}</span>
              {canManage && (
                <span className="row-actions">
                  <button className="link" onClick={() => setDraft(toDraft(x))}>
                    {t('Düzenle')}
                  </button>
                  <button className="link" onClick={() => setDraft({ ...toDraft(x), id: null, name: t('{name} (kopya)', { name: x.name }) })}>
                    {t('Kopyala')}
                  </button>
                  <button className="link danger" onClick={() => setConfirm(x)}>
                    {t('Sil')}
                  </button>
                </span>
              )}
            </header>
            {x.description && <p className="muted small">{x.description}</p>}
            <ol className="bt-lines">
              {x.lines.map((l, i) => (
                <li key={i}>
                  <span className={`bt-kind bt-${l.kind}`}>{KIND[l.kind]}</span> {l.name} · <b>{pct(num(l.percent))}</b> · <span className="muted">{placeText(l)}</span>
                </li>
              ))}
            </ol>
            {confirm?.id === x.id && (
              <div className="tp-confirm" role="alertdialog" aria-label={t('Şablonu sil')}>
                <p>{t('"{name}" şablonu silinsin mi? Bu şablonla planlanmış hakedişler olduğu gibi kalır.', { name: x.name })}</p>
                <div className="row-actions">
                  <button className="primary danger" onClick={() => void remove(x)}>
                    {t('Sil')}
                  </button>
                  <button className="chip" onClick={() => setConfirm(null)}>
                    {t('Vazgeç')}
                  </button>
                </div>
              </div>
            )}
          </article>
        ))}
      </div>
      {canManage && !draft && (
        <button className="primary" onClick={() => setDraft(blank())}>
          {t('Yeni şablon')}
        </button>
      )}
      {draft && (
        <form className="bt-editor" onSubmit={save}>
          <h4>{draft.id ? t('Şablonu düzenle') : t('Yeni şablon')}</h4>
          <div className="inline-form">
            <input aria-label={t('Şablon adı')} placeholder={t('Şablon adı (ör. Avans %20 / 3 ara / Final)')} value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} required maxLength={200} />
            <input aria-label={t('Açıklama')} placeholder={t('Açıklama (isteğe bağlı)')} value={draft.description} onChange={(e) => setDraft({ ...draft, description: e.target.value })} maxLength={1000} className="grow" />
          </div>
          <table className="grid bt-grid">
            <thead>
              <tr>
                <th>{t('Hakediş adı')}</th>
                <th>{t('Tür')}</th>
                <th className="num">{t('Oran (%)')}</th>
                <th className="num" title={t('0 = sözleşme başı, 50 = dönem ortası, 100 = sözleşme sonu')}>
                  {t('Dönemdeki yeri (%)')}
                </th>
                <th className="num" title={t('O noktadan sonra (eksi: önce) kaç takvim günü')}>
                  {t('± gün')}
                </th>
                <th />
              </tr>
            </thead>
            <tbody>
              {draft.lines.map((l, i) => (
                <tr key={i}>
                  <td>
                    <input aria-label={t('Hakediş adı')} value={l.name} onChange={(e) => setLine(i, { name: e.target.value })} required maxLength={200} />
                  </td>
                  <td>
                    <select aria-label={t('Tür')} value={l.kind} onChange={(e) => setLine(i, { kind: e.target.value as BillingKind })}>
                      {(Object.keys(KIND) as BillingKind[]).map((k) => (
                        <option key={k} value={k}>
                          {KIND[k]}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td className="num">
                    <NumberInput aria-label={t('Oran (%)')} value={l.percent} onChange={(v) => setLine(i, { percent: v })} required className="billing-pct" />
                  </td>
                  <td className="num">
                    <input type="number" aria-label={t('Dönemdeki yeri (%)')} min={0} max={100} step="any" value={l.position} onChange={(e) => setLine(i, { position: e.target.value })} className="bt-small" />
                  </td>
                  <td className="num">
                    <input type="number" aria-label={t('± gün')} step={1} value={l.offset_days} onChange={(e) => setLine(i, { offset_days: e.target.value })} className="bt-small" />
                  </td>
                  <td>
                    <button type="button" className="chip" aria-label={t('{name} sil', { name: l.name })} disabled={draft.lines.length === 1} onClick={() => setDraft({ ...draft, lines: draft.lines.filter((_, j) => j !== i) })}>
                      ✕
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
            <tfoot>
              <tr>
                <th colSpan={2}>
                  <button type="button" className="link" disabled={draft.lines.length >= 24} onClick={() => setDraft({ ...draft, lines: [...draft.lines, { name: t('Ara hakediş'), kind: 'progress', percent: '', position: '50', offset_days: '0' }] })}>
                    {t('+ Satır ekle')}
                  </button>
                </th>
                <th className={Math.round(sum * 100) / 100 > 100 ? 'num billing-bad' : 'num'}>{pct(num(sum))}</th>
                <th colSpan={3} />
              </tr>
            </tfoot>
          </table>
          <p className="muted small">{t('Uygulanınca her satır, projenin sözleşme başlangıç ve bitiş tarihlerine göre tarihlenmiş bir planlı hakediş olur; tarihleri ve oranları sonra projede düzenleyebilirsiniz.')}</p>
          <div className="row-actions">
            <button className="primary">{t('Kaydet')}</button>
            <button type="button" className="chip" onClick={() => setDraft(null)}>
              {t('Vazgeç')}
            </button>
          </div>
        </form>
      )}
    </div>
  )
}
