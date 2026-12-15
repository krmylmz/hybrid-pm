# ADR 0023 — İşlerim listesi, hızlı efor girişi ve zamanlayıcı

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-502: kişiye atanmış işler, planlanan / harcanan / kalan efor ve son
tarihler. FR-504: iş üzerinden hızlı efor girişi ve başlat / durdur
zamanlayıcısı. "İşlerim" menüsü yalnızca haftalık zaman çizelgesini
(ADR 0017) gösteriyordu.

## Karar

- `GET /my-work?today=&done=true`: kullanıcının görebildiği bütün
  projelerden, atanan kişisi kendisi olan (`work_item.assignee_id`) ya da
  kaynağına atama (`assignment`) yapılmış işler. Silinen işler ve arşivli
  projeler hariç; bitenler (pano `done` sütunlarındaki durumlar) yalnızca
  istenirse.
- Bitiş = son tarih (`deadline`), yoksa kaydedilmiş planlanan bitiş. Gruplar:
  gecikmiş, bugün, bu hafta (pazar dahil), daha sonra, tarihsiz. "Bugün"
  istemcinin yerel günü (`today`), verilmezse UTC.
- Efor: kişiye planlanan saat (atama), kişinin girdiği toplam ve bugünkü
  saat, işin herkesten toplam harcanan saati. Kalan = işin kalan saati; boşsa
  tahmin − toplam harcanan (en az 0), "tahmini" diye işaretlenir.
- Hızlı efor girişi mevcut `POST /time-entries` (taslak, maliyet anlık
  görüntüsü, günde en çok 24 saat) ve isteğe bağlı `PATCH remaining_hours`
  ile yapılır; yeni yazma ucu yok.
- Zamanlayıcı tarayıcıda (`localStorage`, aynı anda tek zamanlayıcı).
  Durdurunca süre çeyrek saate yuvarlanır (en az 0,25) ve giriş kutusuna
  yazılır; kayıt kullanıcı "Ekle"ye basınca oluşur.
- Web: "İşlerim" menüsünde iki sekme: **İşlerim** listesi ve **Zaman
  çizelgesi**. Başlığa tıklayınca detay paneli (ADR 0022) açılır.

## Varsayımlar ve sınırlar

- Zamanlayıcı sunucuda tutulmaz; başka cihazda görünmez.
- Hızlı giriş her zaman bugüne yazar; geçmiş günler zaman çizelgesinden.
