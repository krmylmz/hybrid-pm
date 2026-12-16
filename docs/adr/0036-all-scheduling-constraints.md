# ADR 0036 — Tüm MS Project kısıtları ve bağımlılık düzenleme

- Durum: Kabul edildi
- Tarih: 2026-12-16
- İlgili: FR-204, FR-207, FR-1004, ADR 0008, ADR 0031

## Bağlam

MS Project içe aktarma testinde "Must Finish On", "As Late As Possible",
"Start No Later Than" ve "Finish No Earlier Than" kısıtları ASAP'a
çevriliyor ve uyarı veriyordu. Kısıt ve öncül/ardıl ilişkileri (tür, gecikme)
web'de düzenlenemiyordu; Gantt'ta yalnızca sürükleyerek FS bağlantı vardı.

## Karar

- `constraint_type` sekiz değer alır: `asap`, `alap`, `must_start_on`,
  `must_finish_on`, `start_no_earlier_than`, `start_no_later_than`,
  `finish_no_earlier_than`, `finish_no_later_than` (migration 0019).
  `asap` ve `alap` tarihsizdir, diğerleri tarih ister.
- Motor (`internal/schedule`): başlangıç ve bitiş için alt sınır (ileri geçiş)
  ve üst sınır (geri geçiş, geç tarihleri kısar). Üst sınırı aşan iş negatif
  bolluk alır ve kritik olur; "… -de başlamalı/bitmeli" = alt + üst sınır,
  tutmazsa uyarı. ALAP: geri geçişten sonra işin başlangıcı geç başlangıcına
  sabitlenir ve ileri geçiş tekrar çalışır; proje bitişi değişmez.
- Özet işte: SNET, MSO'nun başlangıcı, bitiş üst sınırı (FNLT, MFO) ve ALAP
  tüm yapraklara geçer; FNET ve başlangıç üst sınırı yalnızca kendi
  çubuğunda kontrol edilir (uyarı).
- MSPDI kodları 0..7 birebir eşlenir; tarihsiz tarihli kısıt ASAP + uyarı.
- Web: iş detay panelinde "Kısıt" alanı ve "Bağımlılıklar" bölümü (öncüller,
  ardıllar; tür FS/SS/FF/SF ve gecikme düzenlenir, proje içinden anahtar veya
  başlıkla iş seçilerek eklenir).

## Sonuçlar

- Mevcut veriler değişmez (eski dört tür yeni kümenin alt kümesi).
- ALAP işleri kritik görünebilir (bolluğu kullanır); MS Project de böyle
  gösterir.
