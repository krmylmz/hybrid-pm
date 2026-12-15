# ADR 0003 — Gantt: açık kaynak çekirdek üzerine kendi bileşenimiz

- Durum: Yerini ADR 0010 aldı (kendi bileşenimiz, bağımlılıksız)
- Tarih: 2026-12-15

## Karar

- Gantt arayüzü açık kaynak bir çekirdek üzerine kendi bileşen katmanımızla yapılır.
- Zamanlama hesabı her durumda backend'de (`internal/schedule`); arayüz yalnızca gösterir
  ve önizler. Tek doğruluk kaynağı sunucu.
- Çekirdek, faz 0 spike'ında 5.000 satır, 60 fps kaydırma ve sürükle-bırak ölçülerek seçilir.

## Açık nokta

Ürün ticari kullanıma açılmadan önce seçilen çekirdeğin lisansı ve yaklaşım yeniden
gözden geçirilir.
