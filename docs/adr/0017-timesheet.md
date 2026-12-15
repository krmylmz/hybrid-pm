# ADR 0017 — Zaman girişi (timesheet) ve onay

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15
- İlgili: FR-503, FR-505, FR-506, FR-507; ADR 0013 (maliyet), ADR 0014 (kazanılmış değer)

## Bağlam

Kazanılmış değerdeki gerçekleşen maliyet (AC) onaylı `time_entry`
kayıtlarından gelir, ama kayıt girmenin bir yolu yoktu. RAYS (2026-12-15):
"bu çok önemli bir ekran".

## Karar

- Herkes kendi zamanını girer: kayıt, kullanıcının kendi kaynağına (`resource`)
  yazılır; kaynak yoksa ilk girişte oluşturulur (rolü boş, sonradan
  Kaynaklar ekranından verilir).
- Zaman girmek için işin projesinde yazma yetkisi gerekir (üye/PM; izleyici
  değil). Arşivlenmiş projeye zaman girilmez.
- Maliyet giriş anında dondurulur: o gün geçerli kişisel oran, yoksa rol
  oranı. Oran yoksa saat yine kaydedilir, maliyet boş kalır. Saat
  değişirse aynı günün oranı yeniden alınır.
- Kişi başına günde en fazla 24 saat; saat 0'dan büyük, iki ondalık.
- Akış: taslak → (hafta gönderilir) onayda → onaylandı | reddedildi.
  Reddedilen kayıt düzeltilince taslağa döner. Onaydaki ve onaylı kayıt
  sahibi tarafından değiştirilemez (409).
- Onay: işin projesinde PM rolü olan (admin/PMO her projede). Kendi zamanını
  yalnızca admin onaylayabilir. Ret gerekçesi zorunlu.
- Onaylı kayıt veritabanında kilitlidir (`app.lock_approved_time` tetikleyicisi:
  güncelleme ve silme reddedilir). Düzeltme gerekirse ileride ters kayıt.
- API: `GET /timesheet?week=` (Pazartesi–Pazar; atanmış canlı işler + haftanın
  kayıtları, gün toplamları, durum sayıları), `POST /time-entries`,
  `PATCH/DELETE /time-entries/{id}`, `POST /timesheet/submit {week}`,
  `GET /time-approvals`, `POST /time-approvals {ids, action, note}`.
- Web "İşlerim": haftalık tablo (iş × gün), kalan iş güncelleme (FR-505),
  haftayı onaya gönderme ve yönetici için onay bölümü (kişiye göre gruplu,
  toplu onay/ret).

## Varsayımlar (açık)

- Hafta Pazartesi başlar; dönem kilidi (ay kapanışı) ve fazla mesai kuralı yok.
- Hücre başına bir kayıt düzenlenir; aynı gün aynı işe birden çok kayıt
  varsa toplam salt okunur gösterilir.
- Etkinlik türü ve faturalanabilirlik API'de var; ekranda varsayılan
  (development, faturalanır) kullanılır.
- Günlük toplam 8 saati aşınca kırmızı gösterilir (kaynak takvimi henüz yok).
