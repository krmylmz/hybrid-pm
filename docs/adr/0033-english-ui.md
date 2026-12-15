# ADR 0033 — İngilizce arayüz

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Bağlam

Gereksinimlerin faz 3 kapsamı: çok dilli arayüz, önce Türkçe ve İngilizce,
ardından Korece. Arayüz metinleri bileşenlerde Türkçe yazılıydı. Yeni bir npm
bağımlılığı (i18next vb.) eklemeden, kodu okunur tutarak çeviri istiyoruz.

## Karar

- `web/src/i18n`: `t('Türkçe metin', { yer: değer })`. Anahtar Türkçe metnin
  kendisi; `en.ts` Türkçe → İngilizce sözlük. Eksik çeviri Türkçe görünür,
  boş kalmaz. `{ad}` yer tutucuları iki dilde aynı olmak zorunda.
- `npm run i18n` (`scripts/i18n-check.mjs`, `make test` ve CI içinde):
  `t()` anahtarı düz metin olmalı, her anahtarın İngilizcesi olmalı, `en.ts`
  içinde kullanılmayan kayıt kalmamalı, yer tutucular eşleşmeli.
- Dil seçimi: oturum açıkken kullanıcının `app_user.locale` alanı
  (`PATCH /api/v1/auth/me {locale: tr|en}`; e-postalar da bu dili kullanır).
  Giriş ekranında tarayıcıda (`localStorage`) tutulur, ilk açılışta tarayıcı
  dili Türkçe değilse İngilizce. Giriş yapılınca o anki dil kullanıcıya
  kaydedilir. Dil değişince sayfa yeniden yüklenir (modül düzeyindeki
  etiketler de değişsin diye; React context gerekmiyor).
- Biçimler: sayılar `toLocaleString(locale)` (`tr-TR` / `en-GB`), yüzde
  `pct()` (%40 / 40%), tarih `dmy()` (15.01.2027 / 15/01/2027).
- Sunucunun varsayılan board sütun adları (Yapılacak, Devam ediyor,
  İncelemede, Tamamlandı) İngilizcede `colName()` ile çevrilir; kullanıcının
  verdiği adlar olduğu gibi kalır.

## Varsayımlar / sonraki adımlar

- Kullanıcı verisi (iş başlıkları, takvim adları), sunucunun ürettiği
  bildirim başlık/gövdeleri ve içe aktarma uyarıları çevrilmez. API hata
  mesajları zaten İngilizce; Türkçe arayüz bilinen hataları kendi metniyle
  gösterir.
- Korece sonraki adım: `ko.ts` + `Lang` türüne ekleme + sunucuda `Locales`.
