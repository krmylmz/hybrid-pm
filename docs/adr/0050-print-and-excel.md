# ADR 0050 — Yazdırma düzeni, sekmelerden Excel, dışa aktarmanın yeri

- Durum: Kabul edildi
- Tarih: 2026-12-27
- İlgili: FR-401, FR-802, FR-807, FR-1004, ADR 0010, ADR 0038

## Bağlam

RAYS: proje sayfalarındaki içe/dışa aktarma metin linkleri kalkmalı (ayrı sekme
var); Gantt ve raporların çıktı taslağı olmalı; liste gibi sekmelerdeki veri
Excel'e aktarılabilmeli.

## Karar

- **Tek yer:** "İçe / dışa aktar" sekmesi. Dışa aktarma (MS Project XML, tam iş
  listesi Excel/CSV) projeyi gören herkese, içe aktarma yöneticilere açıktır.
- **Excel:** `ExportButton` ekrandaki veriyi (süzgeçler ve kullanıcının diliyle)
  indirir. Dosya tarayıcıda `web/src/xlsx.ts` ile üretilir: npm bağımlılığı yok,
  sayı, tutar, yüzde ve tarih hücreleri gerçek tiptedir, başlık satırı sabit ve
  filtrelidir. Sunucudaki `internal/export` API kullanıcıları için kalır.
- **Yazdırma:** `PrintDialog` tam ekran önizleme (A4/A3, yatay/dikey, başlık,
  not); PDF'i tarayıcının yazdırma penceresi üretir. Her çıktıda kurum, başlık,
  kapsam, tarih ve yazdıran bulunur; renkler temadan bağımsız olarak açıktır.
  - Raporlar ve proje özeti `PrintReport` ile ekrandaki içeriğin aynısını akıtır.
  - Gantt sanal kaydırmalı olduğu için `GanttPrint` sayfa sayfa yeniden çizer:
    sayfa genişliğine sığdırma ya da sabit ölçek (yan yana sayfalar), tarih
    aralığı, baseline, bağlantılar, lejant, sayfa numarası. En fazla 200 sayfa.

## Sonuçlar

- Yeni bir rapor `PrintReport` ve `ExportButton` ile sarılır; ayrı şablon yok.
- Rapor çıktılarında sayfa numarası CSS sayfa kenar kutularıyla yazılır;
  desteklemeyen tarayıcıda (eski Safari/Firefox) numara görünmez.
