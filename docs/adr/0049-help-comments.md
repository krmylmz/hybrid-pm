# ADR 0049 — Yardım taleplerine yorum

- Durum: Kabul edildi
- Tarih: 2026-12-27
- İlgili: FR-309, FR-901, ADR 0022, ADR 0028, ADR 0039

## Bağlam

RAYS: Yardım havuzundaki taleplere yorum yazılabilmeli. İşin kendi yorumları
var ama havuzda görünmüyor ve talebin konuşması işin genel akışına karışıyor.

## Karar

- `help_comment` tablosu (migration 0030, RLS): talep, yazan, metin (1-5000),
  @anmalar, düzenleme ve silme zamanı. İşin `comment` tablosu kullanılmaz.
- Kurallar iş yorumlarıyla aynı (ADR 0022): projeyi okuyabilen herkes yazar
  (rolü salt okunur olanlar hariç), kapanmış talebe de yazılabilir; yazan kendi
  yorumunu düzenler ve siler, proje yöneticisi hepsini silebilir.
- `GET/POST /help-requests/{id}/comments`, `PATCH/DELETE /help-comments/{id}`;
  talep listesi `comments` sayısını taşır.
- Bildirim: anılanlara `mention`; isteyene, yardım edene ve daha önce yorum
  yazanlara `help_comment` (varsayılan yalnızca uygulama içi).
- Ekran: talep kartında "Yorumlar (n)" (havuz ve iş paneli). @anma kutusu
  `web/src/mentions.tsx` ile iş yorumlarıyla ortaktır.

## Sonuçlar

- Talep yorumları işin "Yorumlar" sekmesinde görünmez; `audit_log`'a yazılır.
