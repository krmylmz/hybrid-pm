# ADR 0021 — Sprint raporları: burn-down, burn-up, velocity

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-803: burn-down, burn-up, velocity ve sprint raporu. Sprint başlangıcı ve
kapanışında taahhüt edilen ve tamamlanan puanlar ADR 0019 ile saklanıyor;
gün gün ilerleme için geçmiş gerekiyordu.

## Karar

- **Günlük anlık görüntü** (`sprint_day`, migration 0013, RLS): sprint ve gün
  (UTC) başına bir satır; kapsam ve biten SP, tahmin ve kalan saat, iş
  sayıları. Aktif sprintin işlerini değiştirebilecek her yazma (iş öğesi
  oluşturma / güncelleme / silme, backlog taşıma, sprint başlatma ve
  kapatma) o günün satırını canlı toplamlardan yeniden yazar. Değişiklik
  olmayan gün bir önceki değeri taşır. Ayrı bir zamanlanmış iş yok.
- **Rapor** (`GET /sprints/{id}/report`): sprint başlangıcından bitişine her
  gün için ideal çizgi (taahhüt edilen SP ve saat, proje takviminin iş
  günlerine eşit dağıtılarak gün sonunda sıfıra iner), kapsam, biten, kalan
  SP ve kalan saat; kapsam değişimi (son kapsam − taahhüt); sprintteki işler.
  Bugünden ve kapanış gününden sonrası boştur.
- **Velocity** (`GET /projects/{key}/velocity`): son 10 kapalı sprintin
  taahhüt ve tamamlanan SP/saat değerleri, son üç sprintin ortalaması.
- Story point ve saat ayrı serilerdir; birbirine çevrilmez (ADR 0004).
- Web: proje içinde **Sprintler** sekmesi; burn-down (SP / saat), burn-up,
  velocity grafiği, günlük veri tablosu.

## Varsayımlar (onay bekleyen)

- Gün sınırı UTC; kişi saat dilimi henüz kullanılmıyor.
- Bu sürümden önce başlamış sprintlerin geçmişi yok; grafik ilk değişiklik
  gününden başlar.
- Kalan saat: bitmemiş işlerin `remaining_hours` değeri, yoksa `estimate_hours`.
