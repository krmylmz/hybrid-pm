import { t, lang } from './i18n'

// ExportFiles is the export half of the "İçe / dışa aktar" tab (ADR 0050):
// whole-project files for everyone who sees the project. Tabs export what
// they show with their own Excel button.
export default function ExportFiles({ projectKey }: { projectKey: string }) {
  const base = `/api/v1/projects/${projectKey}`
  return (
    <section className="imp">
      <h3 className="imp-title">{t('Dışa aktar')}</h3>
      <div className="imp-sources">
        <div className="imp-box imp-source">
          <h3>{t('MS Project (XML)')}</h3>
          <p className="small muted">{t('Plan, bağlantılar, kaynaklar ve atamalar. MS Project\'te Dosya > Aç ile açılır.')}</p>
          <a className="button" href={`${base}/export/msproject`}>
            {t('XML indir')}
          </a>
        </div>
        <div className="imp-box imp-source">
          <h3>{t('İş listesi (Excel / CSV)')}</h3>
          <p className="small muted">{t('Projedeki bütün işler, açıklamalarıyla birlikte. Yalnızca ekranda gördüğünüzü almak için ilgili sekmedeki "Excel\'e aktar" düğmesini kullanın.')}</p>
          <span className="row-actions">
            <a className="button" href={`${base}/work-items/export?format=xlsx&lang=${lang}`}>
              {t('Excel indir')}
            </a>
            <a className="button" href={`${base}/work-items/export?format=csv&lang=${lang}`}>
              {t('CSV indir')}
            </a>
          </span>
        </div>
      </div>
    </section>
  )
}
