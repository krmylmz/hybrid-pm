# ADR 0018 — Bütçe ve bütçe / plan / gerçekleşen karşılaştırması

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-602: proje ve faz bütçesi; işçilik (saat ve tutar) ve işçilik dışı
kalemler. FR-604: bütçe, planlanan ve gerçekleşen karşılaştırması; sapma
eşiği uyarıları. `budget_line` tablosu 0001'den beri vardı ama API'si
yoktu. Planlanan maliyet ADR 0013, onaylı zaman ve maliyet anlık görüntüsü
ADR 0017 ile geldi.

## Karar

- **Bütçe kalemleri** (`POST /projects/{key}/budget-lines`,
  `PATCH|DELETE /budget-lines/{id}`): proje geneline ya da projenin bir iş
  öğesine (genellikle faz) bağlanır. Tür `labor` (tutar + isteğe bağlı saat)
  ya da `expense` (yalnızca tutar). Para birimi verilmezse projeninki.
  Kalemler toplanır: bir öğenin bütçesi kendi kalemleri + alt ağacındakiler,
  projenin bütçesi tüm kalemler.
- **Karşılaştırma** (`GET /projects/{key}/budget`): proje toplamı ve altında
  bütçe olan her öğe için bütçe, planlanan, gerçekleşen, kalan, plan sapması,
  tüketim yüzdeleri ve seviye.
  - Planlanan = güncel planın işçilik maliyeti ve saati (ADR 0013, alt ağaçla).
  - Gerçekleşen = **onaylı** zaman girişleri: saat her zaman, maliyet kayıtta
    dondurulan tutardan (ADR 0017), giriş gününün kuruyla.
  - Tüm tutarlar proje para biriminde. Başka para birimindeki kalem bugünün
    (ya da öncesindeki en yakın) elle girilen kuruyla çevrilir. Kur ya da oran
    eksikse tutar dışarıda kalır, uyarı verilir ve `complete: false` olur;
    sessizce 0 sayılmaz.
- **Eşikler** (`PATCH /projects/{key}/budget`, `warn_pct`, `alert_pct`;
  varsayılan %90 ve %100, migration 0010): planlanan ya da gerçekleşen
  işçilik maliyeti veya saati işçilik bütçesinin uyarı eşiğine ulaşırsa
  `amber`, aşım eşiğine ulaşırsa `red`. İşçilik bütçesi yokken işçilik
  maliyeti varsa `red`. Bütçe hiç yoksa `none` (maliyet varsa uyarı).
- **Yetki**: projeyi okuyan herkes görür; kalemleri ve eşikleri projenin
  yöneticileri (pm, admin, PMO) değiştirir. Arşivli projede değişiklik yok.
  Her değişiklik `audit_log`'a yazılır.
- Web: proje içinde **Bütçe** sekmesi (özet kartlar, bütçe/plan/gerçekleşen
  tablosu, kalemler, eşikler).

## Varsayımlar (onay bekleyen)

- İşçilik dışı gerçekleşen gider yok: doğrudan gider girişi (FR-605, v1)
  gelene kadar `actual_expense` 0.
- Gerçekleşen yalnızca onaylı zamandır; taslak ve onay bekleyen saatler sayılmaz.
- Eşik uyarıları ekranda ve API'de; e-posta / uygulama içi bildirim
  bildirimler adımında (FR-901) eklenecek.
- Bütçe revizyonları ve onay geçmişi (FR-609, v2) yok; `revision` sütunu 1
  kalır. Değişiklik izi `audit_log`'da.
- Raporlama para birimine çevrim yok; her şey proje para biriminde.
- Silinen bir öğeye bağlı kalem yalnızca proje toplamında sayılır (uyarıyla).
