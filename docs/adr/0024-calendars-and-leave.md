# ADR 0024 — Çalışma takvimleri ve izinler

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-404: şirket ve ülke tatilleri (TR, KR) ile kişi izinleri. FR-701 kapasite
hesabı (çalışma takvimi × günlük saat − izinler) bunlara dayanır. `calendar`
ve `calendar_exception` tabloları 0001'den beri vardı ama API ve ekranı
yoktu; planlama motoru proje takvimi yoksa Pazartesi–Cuma kullanıyordu.

## Karar

- Migration 0015: `calendar.is_default` (kiracı başına en çok bir),
  `country` (iki harf), ad benzersiz (büyük/küçük harf duyarsız), hafta
  günleri 1–7; `resource_leave` (RLS) tam gün (`hours` boş) ya da gün başına
  saat, tür (yıllık, hastalık, eğitim, diğer), en çok bir yıl.
- **Takvimler** (`/calendars`): herkes okur; admin ve PMO tanımlar. Hafta
  düzeni, günlük saat, üst takvim (döngü reddedilir; alt takvimin aynı gün
  kaydı önceliklidir), istisna günleri (`PUT/DELETE /calendars/{id}/days/{day}`:
  tatil ya da çalışma günü). Kullanılan takvim silinemez.
- **Varsayılan takvim**: takvimi olmayan proje ve kaynaklar onu kullanır;
  yoksa Pazartesi–Cuma, 8 saat. Varsayılan takvim atanınca takvimsiz
  projelerin planlaması (önizleme, Gantt, sprint ideal çizgisi, EV) bu
  takvimle yapılır.
- **Proje ve kaynak takvimi**: `PATCH /projects/{key}` ve
  `PATCH /resources/{id}` ile `calendar_id`.
- **Hazır tatiller** (`POST /calendars/{id}/holidays {year}`): takvimin
  ülkesine göre sabit tarihli resmî tatiller (TR 7, KR 8 gün); var olan
  günler korunur. Hicri / ay takvimine bağlı bayramlar (Ramazan, Kurban,
  Seollal, Chuseok, Buda'nın doğumu) ve telafi tatilleri her yıl değiştiği
  için elle girilir. Arife yarım günleri de elle (çalışma günü + saat).
- **İzinler** (`/leaves`): kişi kendi iznini girer ve siler (`resource: me`,
  kaynak ilk kayıtta oluşur); admin ve PMO herkesinkini. Aynı kaynağın
  çakışan izni reddedilir.
- Web: "Kaynaklar" menüsünde **Takvimler** ve (admin / PMO) **İzinler**
  sekmeleri; "İşlerim" menüsünde **İzinlerim** sekmesi.

## Varsayımlar ve sınırlar

- Takvimin istisna günündeki saat (`hours`) şimdilik yalnızca kapasite
  hesabında kullanılacak (madde 4b); planlama motoru günleri tam sayar.
- İzin onay akışı yok; kayıt doğrudan geçerlidir.
