# ADR 0038 — Raporlar: sekmeler ve grafikler

- Durum: Kabul edildi
- Tarih: 2026-12-16
- İlgili: FR-802, FR-804, FR-702, ADR 0025, ADR 0026, ADR 0027, ADR 0039

## Bağlam

Raporlar ekranı tek bir efor tablosuydu. RAYS: ekran kendi içinde sekmeli
olmalı, her sekme ayrı bir raporu temsil etmeli ve raporlarda grafiksel
gösterim olmalı.

## Karar

- Raporlar = sekmeler (seçili sekme tarayıcıda `hpm.reports.tab`):
  - **Proje durumu** (FR-802): `GET /reports/projects?portfolio=&today=`,
    çağıranın görebildiği her proje için o projenin "Özet" sekmesinin
    (ADR 0026) rakamları: yaprak ilerleme, geciken / riskli iş sayısı,
    bütçe toplamları (proje para biriminde), sıradaki açık kilometre taşı,
    açık yardım talebi. En çok 100 proje (`truncated`). Projeler farklı para
    birimi kullanabildiği için grafikler bütçeyi yüzde olarak karşılaştırır.
  - **Efor** (FR-804): mevcut rapor; üstte toplam kutucukları ve ilk
    gruplamaya göre grafik (hafta / ay = zaman sütunları, diğerleri yatay
    çubuk; onaylı ve onay bekleyen ayrı renk). Tablo ve indirme aynı kalır.
  - **Kaynak kullanımı** (FR-702): kapasite raporunun (ADR 0025) grafiği:
    haftalık toplam yük sütunları ve kapasite çizgisi, kişi başına kullanım
    yüzdesi, %100 referans çizgisi.
  - **Yardım talepleri** (ADR 0039): dönemlik sayılar, üstlenme ve çözüm
    süresi medyanı, haftalık açılan / çözülen, proje ve aciliyet dağılımı,
    en çok yardım edenler. Tarayıcıda havuz listesinden hesaplanır.
- Grafikler `web/src/charts.tsx`: bağımlılıksız SVG (Gantt gibi, ADR 0010):
  `ColumnChart`, `BarList`, `Donut`, `Tiles`. Renkler doğrulanmış referans
  paletin ilk beş slotu (`.viz` üzerinde açık / koyu değerler), seri başına
  sabit sırada; durum renkleri (yeşil / sarı / kırmızı) ayrı tutulur. Her
  grafikte üzerine gelince değer gösterilir ve yanında aynı rakamların
  tablosu vardır. SVG gerçek piksel genişliğinde çizilir (ResizeObserver),
  böylece yazılar ölçeklenmez.

## Sonuçlar

- Yeni rapor = yeni sekme + gerekirse bir `GET /reports/...` uç noktası.
  Hakediş raporu bu yapıya eklenecek.
- Proje durumu raporu her proje için panoyu ayrı hesaplar; 100 projede
  yavaşlarsa toplu sorguya çevrilir.
