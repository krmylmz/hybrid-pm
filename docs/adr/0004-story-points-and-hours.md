# ADR 0004 — Story point ve saat birbirinden bağımsız

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Karar

Story point ile saat arasında dönüşüm yapılmaz. Story point sprint planlama ve
velocity için; saat efor, maliyet ve kapasite hesabı için kullanılır.

## Sonuçlar

- `work_item.story_points` ve `estimate_hours` / `remaining_hours` ayrı alanlardır.
- Maliyet ve kapasite raporları yalnızca saatlerden beslenir; story point'i olan
  ama saat tahmini olmayan işler kapasite raporunda "tahminsiz" olarak işaretlenir.
