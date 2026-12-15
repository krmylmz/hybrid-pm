# ADR 0019 — Backlog ve sprint yönetimi

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-407 (backlog: önceliklendirme, sprint'e taşıma) ve FR-408 (sprint: başlat,
kapat, kapasite, bitmeyenleri taşıma). `sprint` tablosu ve
`work_item.sprint_id` 0001'den beri vardı; API ve ekran yoktu. Board
(FR-409) ve burn-down / velocity (FR-803) sonraki adımlar.

## Karar

- **Backlog öğeleri**: story, görev (task) ve bug. Subtask'lar üst
  öğeleriyle sprint'e girer; faz, epic, feature ve milestone kapsayıcıdır.
  Her öğe en yakın epic/feature atasıyla gruplanır (`epic_key`).
- **Sıra**: yeni `work_item.backlog_rank` (migration 0011), projenin tüm
  backlog öğeleri için tek sıra. `sort_order` ağaçtaki kardeş sırası olarak
  kalır (WBS). `POST /projects/{key}/backlog/move` (`ids`, `sprint_id`,
  `before`): öğeleri bir sprint'e ya da backlog'a taşır ve verilen öğenin
  önüne yerleştirir; sıra 1..n olarak yeniden yazılır. Yazma yetkisi
  (member) yeter.
- **Sprint yaşam döngüsü**: planned → active → closed; projede en fazla bir
  aktif sprint (kısmi benzersiz indeks). Başlatınca `committed_points/hours`,
  kapatınca `completed_points/hours` dondurulur (velocity için). Kapatırken
  bitmeyen işler seçilen planlı sprint'e ya da backlog'a taşınır. Kapalı
  sprint değişmez ve içine iş planlanamaz. Yalnızca planlı sprint silinir
  (işleri backlog'a döner). Sprint işlemleri projenin yöneticilerinde
  (pm, admin, PMO).
- **Bitmiş**: durum `done`. Board sütunları gelince proje bazında "bitmiş"
  durum kategorisi bu tek noktadan (`doneStatuses`) genişleyecek.
- **Sorumlu**: yeni `work_item.assignee_id` (FR-304), iş öğesi
  oluşturma/güncellemede; devre dışı olmayan bir kiracı kullanıcısı olmalı.
- **Kapasite**: sprint için story point ve saat kapasitesi; ekranda SP
  kapasitesi aşılınca uyarı. Story point ile saat birbirine çevrilmez (ADR 0004).
- Web: proje içinde **Backlog** sekmesi; aktif ve planlı sprintler, backlog,
  sürükle-bırak ile sıralama ve taşıma, sprint oluşturma/başlatma/kapatma.

## Varsayımlar (onay bekleyen)

- Sorumlu proje üyesi olmak zorunda değil (kiracıdaki herhangi bir aktif
  kullanıcı); ekran yalnızca proje üyelerini önerir.
- Sprint projeye bağlı; takım bazlı sprint (team_id) ve takım kapasitesi
  (FR-708, v1) yok.
- Backlog'da bitmiş ve sprint'te olmayan işler görünmez.
