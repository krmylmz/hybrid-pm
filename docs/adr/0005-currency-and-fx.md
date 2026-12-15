# ADR 0005 — Ana para birimi, raporlama para birimi ve elle kur girişi

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Karar

- Bir ana para birimi ve bir raporlama para birimi (tenant varsayılanı, proje bazında
  geçersiz kılınabilir).
- Kurlar `fx_rate` tablosuna tarih bazında elle girilir. İlk üç fazda otomatik kur
  entegrasyonu yapılmaz; `source` alanı ileride otomatik beslemeye yer bırakır.
- Ana para biriminden raporlama para birimine çevirimde işlem tarihindeki ya da ondan
  önceki en yakın kur kullanılır.

## Sonuçlar

- Kur yoksa rapor çevirimi yapmaz ve eksik kuru açıkça gösterir; sessizce 1 kabul etmez.

## Ek (2026-12-15): kur ekranı

- API: `GET /fx-rates?currency=&from=&to=` (herkes okur), `PUT /fx-rates`
  (aynı çift ve gün için girer ya da değiştirir), `DELETE /fx-rates/{base}/{quote}/{date}`;
  yazma yalnızca admin ve PMO. Ekran: Ayarlar → Döviz kurları.
- Çevirimde ilgili gün ya da önceki en yakın kur kullanılır; ters yöndeki kur
  da geçerlidir (aynı gün doğrudan kur önceliklidir).
