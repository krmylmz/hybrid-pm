# ADR 0020 — Board (Kanban / Scrum)

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-409: Kanban / Scrum board, WIP limiti, swimlane. Board ekranı kartta
sorumlu ve kalan eforu gösterir. İş öğesi durumu serbest bir koddur
(`todo`, `done` …); proje bazında özel durum ve geçiş kuralları (FR-308) v1.

## Karar

- **Sütunlar** (`board_column`, migration 0012, RLS): her sütun bir durum
  kodu, ad, kategori (`todo`, `in_progress`, `done`), sıra ve isteğe bağlı
  WIP limiti. Kendi sütunu olmayan proje varsayılanları kullanır: Yapılacak
  (`todo`), Devam ediyor (`in_progress`), İncelemede (`review`), Tamamlandı
  (`done`). `PUT /projects/{key}/board/columns` tüm seti değiştirir
  (yöneticiler); en az bir `done` sütunu, benzersiz durumlar, en fazla 12 sütun.
- **Bitmiş tanımı**: `done` kategorisindeki durumlar. Sprint ilerlemesi,
  sprint kapatma ve backlog bunu tek noktadan (`doneStatuses`) kullanır.
- **Board** (`GET /projects/{key}/board?sprint=`): aktif sprint varsa onun
  kartları (Scrum), yoksa kapalı sprintlerde olmayan tüm story/görev/bug'lar
  (Kanban; biten kartlar 14 gün görünür). Sütunu olmayan durumdaki kart ilk
  sütunda görünür. Kart taşımak iş öğesinin durumunu değiştirmektir
  (`PATCH /work-items/{ref}`, yazma yetkisi).
- **WIP limiti** uyarır, engellemez: limit aşılan sütun kırmızı. `done`
  sütunlarında WIP sayılmaz.
- **Kulvar (swimlane)**: sorumluya ya da epic'e göre, ekranda gruplanır.
- Web: proje içinde **Board** sekmesi, sürükle-bırak, kulvar seçimi,
  yöneticiler için sütun düzenleyici.

## Varsayımlar (onay bekleyen)

- Geçiş kuralları yok: her durumdan her duruma geçilebilir (FR-308, v1).
- WIP limiti yalnızca uyarı.
- Kazanılmış değerdeki "bitti = %100" kuralı (ADR 0014) hâlâ yalnızca `done`
  durum koduna bakar; tamamlanma yüzdesi girilen işlerde fark etmez.
