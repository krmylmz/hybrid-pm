# ADR 0012 — Baseline

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-405: projede birden çok baseline ve planın baseline ile karşılaştırılması.
Veri modelinde `baseline` / `baseline_item`: "o anki tarih, efor ve maliyet kopyası".

## Karar

- `baseline` (proje, ad, not, başlangıç/bitiş, alan, zaman) ve
  `baseline_item` (öğe başına WBS, başlık, tip, özet mi, başlangıç, bitiş,
  süre, tahmini saat, story point). İkisi de RLS'li. `baseline_item` satırları
  değiştirilemez (trigger); baseline silinince satırları da silinir.
- **Ne kopyalanır:** planın o anki hesaplanmış hâli, yani `GET /schedule`
  önizlemesinin ve Gantt'ın gösterdiği tarihler (kaydedilmiş tarihler değil).
  Böylece baseline her zaman ekranda görüleni dondurur.
- Proje başına sınırsız baseline; ad proje içinde benzersiz (büyük/küçük harf
  duyarsız). Almak, yeniden adlandırmak ve silmek proje yöneticisi işi;
  okumak ve karşılaştırmak projeyi görebilen herkese açık. Arşivli projede
  baseline alınamaz.
- **Karşılaştırma** (`GET /baselines/{id}/compare`): güncel plan ile baseline
  öğe öğe; başlangıç, bitiş ve süre sapması proje takvimiyle iş günü olarak
  (pozitif = geç), tahmini saat farkı; durum `unchanged` / `changed` /
  `added` / `removed`; proje bitiş sapması.
- Gantt'ta seçilen baseline çubukların altında gri çizgi olarak çizilir,
  tabloda "Sapma" sütunu bitiş sapmasını gösterir.

## Sonuçlar

- **Maliyet kopyası yok:** öğe başına planlanan maliyet henüz hesaplanmıyor
  (atama + oran kartı gelince). O zaman `baseline_item`'a yeni migration ile
  maliyet kolonu eklenir; eski baseline'larda boş kalır.
- Kazanılmış değer (EV) hesapları bu tabloyu kullanacak.
