# ADR 0041 — Tamamlanma yüzdesi geçmişi

- Durum: Kabul edildi
- Tarih: 2026-12-16
- İlgili: FR-607, FR-805, FR-801, ADR 0014, ADR 0026

## Bağlam

Kazanılmış değer (ADR 0014) tamamlanma yüzdesinin yalnızca bugünkü değerini
biliyordu: S-eğrisinde EV tek noktaydı ve geçmiş bir durum tarihi için EV
yanlıştı (bugünün yüzdesiyle hesaplanıyordu). RAYS bunu pilot sonrasına
ertelemişti; 2026-12-16'da sıraya aldı.

## Karar

- `progress_snapshot` (migration 0021, RLS): iş ve UTC gün başına bir satır,
  `percent_complete` ve `status`. `work_item` üzerindeki tetikleyici
  (`app.snapshot_progress`) yüzde ya da durum her değiştiğinde o günün
  satırını yazar / günceller; içe aktarma ve toplu düzenleme dahil her yol
  kapsanır. Migration geçmişi `audit_log`'dan (her günün son yazımı) ve
  bugünkü durumdan doldurur.
- Yüzde kuralı aynı: `percent_complete`, yoksa durum `done` ise %100,
  değilse %0.
- EV(t): bugün ve sonrası için güncel değerler; daha önceki günler için t
  günü ya da öncesindeki son kayıt (yoksa %0). Geçmiş bir durum tarihi de
  geçmişten okunur. S-eğrisinde EV artık durum tarihine kadar bir çizgi.
- `GET /projects/{key}/progress-history`: yaprak işlerin haftalık
  tamamlanma yüzdesi (tahmini saate göre ağırlıklı; hiç tahmin yoksa adet),
  proje başlangıcından ya da ilk kayıttan bugüne. "Özet" sekmesinde
  "Tamamlanma geçmişi" grafiği.

## Sonuçlar

- Gün UTC'dir (sprint günleri gibi, ADR 0021).
- Bir günün içindeki ara değerler tutulmaz; günün son değeri geçerlidir.
- İlerleme geçmişi grafiği bugünkü yaprak kümesini kullanır; sonradan
  silinen işler geçmiş noktalarda yer almaz.
