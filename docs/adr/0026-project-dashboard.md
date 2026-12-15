# ADR 0026 — Proje gösterge paneli

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-801: proje dashboard'u; ilerleme, milestone durumu, bütçe ve
gerçekleşen, geciken işler. Veriler ayrı ekranlarda (liste, bütçe, sprint
raporları) vardı, tek bakışta özet yoktu.

## Karar

- `GET /projects/{key}/dashboard?today=` (proje okuma yetkisi). Tek istekte:
  - **İlerleme**: alt işi olmayan (yaprak) işler, durumlarının pano
    kategorisine göre (todo / in_progress / done, ADR 0020) sayılır; biten
    oranı sayıya ve tahmini saate göre. Story point ayrı toplanır (ADR 0004).
  - **Efor**: girilen ve onaylı saat, tahmin, kalan.
  - **Bütçe**: bütçe ekranının toplamları (ADR 0018); kayıt yoksa boş.
  - **Milestone'lar**: tarih (son tarih, yoksa planlanan bitiş), tamam /
    gecikti / risk / planda.
  - **Geciken işler**: bitmemiş ve tarihi bugünden önce olan yapraklar, en
    çok gecikenden 20 tanesi ve toplam sayı. **Risk**: planlanan bitiş son
    tarihten sonra. **Önümüzdeki 14 gün**: yaklaşan bitişler.
  - **Aktif sprint**: kapsam ve biten SP, kalan gün.
- "Bugün" istemcinin yerel günü; verilmezse UTC.
- Hesap istek anında yapılır; özet tablo yok. Gerektiğinde (ölçülürse)
  gereksinimdeki roll-up tablolarına geçilir.
- Web: proje sayfasında ilk sekme **Özet**; iş başlığına tıklayınca detay
  paneli açılır.
