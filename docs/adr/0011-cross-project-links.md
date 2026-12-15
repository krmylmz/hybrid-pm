# ADR 0011 — Projeler arası bağlantılar

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-208 projeler arasında milestone'dan milestone'a bağımlılık istiyor. ADR 0008
bağlantıları proje içinde tutmuştu; her proje kendi planını ayrı hesaplıyor ve
kaydediyor.

## Karar

- Aynı `dependency` tablosu; şema değişmedi. Önceki öğe başka bir projede
  olabilir, ama o zaman **iki uç da milestone** olmalı.
- Bağlantı ardıl projeden kurulur (`POST /projects/{ardıl}/dependencies`).
  Ardıl projede yazma, önceki projede en az okuma yetkisi gerekir; görülemeyen
  öğe "yok" sayılır (422 `predecessor`).
- **Zamanlama:** ardıl proje, önceki milestone'un **kaydedilmiş** bitiş
  tarihini kullanır (o projede "Planı kaydet" ile yazılan tarih). Bu tarih
  ardıl tarafta süresi 0 olan sanal bir görev olur, bağlantı tipi ve gecikme
  olduğu gibi uygulanır; sonuç listesinde görünmez. Tarih yoksa bağlantı
  yok sayılır ve ardıl milestone'a uyarı düşer.
- Projeler birbirini otomatik yeniden planlamaz: önceki proje planını
  kaydedince ardıl proje bir sonraki önizlemede/kaydetmede yeni tarihi görür.
- **Döngü kontrolü yazarken:** yeni bağlantı, ardıldan önceki öğeye
  ulaşılabiliyorsa (proje içi yaprak bağlantıları + projeler arası
  bağlantılar üzerinden) 409 `dependency_cycle`. Projeler arası bağlantı
  yazmaları kiracı başına advisory lock ile sıraya girer.
- Her iki proje de bağlantıyı listeler (`external: true`, karşı tarafın
  anahtarı ve önceki öğenin tarihi). Gantt'ta kesik çizgili kısa ok ve karşı
  milestone'un anahtarı ile gösterilir.

## Sonuçlar

- Projeler bağımsız planlanmaya devam eder; zincirleme yeniden planlama
  (program seviyesi) ve çok projeli Gantt (FR-410) ileride.
- Bağlantıyı silmek ardıl projede yazma yetkisi ister.
