# ADR 0010 — Gantt: bağımlılıksız, sanallaştırılmış kendi bileşenimiz

- Durum: Kabul edildi (2026-12-15, sahibin onayıyla). ADR 0003'ün "açık kaynak çekirdek" kararının yerini alır.
- Tarih: 2026-12-15

## Bağlam

ADR 0003 Gantt'ı açık kaynak bir çekirdek üzerine kurmayı ve çekirdeği
5.000 satır / 60 fps ölçümüyle seçmeyi söylüyordu. Zamanlama zaten
backend'de (ADR 0008); arayüzün işi yalnızca çizmek ve hareketleri API
çağrısına çevirmek. Hazır Gantt kütüphanelerinin çoğu kendi zamanlama
motorunu, kendi veri modelini ya da ticari lisanslı "pro" katmanını getiriyor.

## Karar

- `web/src/gantt/` altında ek npm bağımlılığı olmayan React + SVG bileşeni.
- Satırlar sanallaştırılır (yalnızca görünen satırlar ve ±8 satır çizilir);
  sol tablo ve üst başlık `position: sticky`.
- Hareketler sunucu kurallarına çevrilir, tarih istemcide hesaplanmaz:
  çubuk sürükleme → `start_no_earlier_than` kısıtı, sağ kenar → `duration_days`
  (projenin takvimiyle iş günü), noktadan sürükleme → FS bağlantı. Her
  yazmadan sonra `GET /schedule` önizlemesi yeniden alınır; "Planı kaydet"
  tarihleri yazar (yalnızca proje yöneticisi).
- `GET /schedule` artık projenin takvimini (`calendar`), `parent_id` ve
  `deadline` döner; istemci hafta sonu/tatil gölgesini ve süreyi buna göre çizer.

## Ölçüm (yerel, Chromium headless, 5.000 öğe / ~7.300 bağlantı)

- Sekme tıklamasından ilk çubuğa: ~0,46 sn (hedef < 1 sn). API: ~80 ms.
- Sürekli kaydırmada ~60 fps.

## Sonuçlar

- Lisans sorusu ortadan kalkar; bileşen tamamen bizim.
- Eksikler (sonraki işler): satır içi düzenleme, sürükleyerek sıralama /
  girinti, bağlantı tipini ve gecikmeyi Gantt'tan değiştirme, PDF/PNG
  dışa aktarma (FR-411), çok projeli Gantt (FR-410), baseline çizgileri (FR-405).
