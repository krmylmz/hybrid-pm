# ADR 0042 — Bildirim metinleri: çok dilli yapı

- Durum: Kabul edildi
- Tarih: 2026-12-16
- İlgili: FR-901, FR-902, FR-1104, ADR 0028, ADR 0033

## Bağlam

Arayüz Türkçe ve İngilizce (ADR 0033), e-posta konu satırı da okuyucunun
dilinde. Ama sistemin yazdığı bildirim gövdeleri sabit metindi: durum
değişikliği "Yapılacak → Tamamlandı", son tarih "2027-03-03", bütçe
"red: 120 % / 100 %", zaman özeti "2 × 13.5 h" ve haftalık gönderim başlığı
Türkçe tarih biçimiyle. İngilizce kullanıcı bunları karışık görüyordu.

## Karar

- `notification.params` (jsonb, migration 0022): sistemin yazdığı her
  bildirim türü verisini ayrıca saklar:
  `status {from, to}`, `deadline_soon` / `milestone_soon {date}`,
  `budget_threshold {level, pct, threshold}`,
  `time_submitted {who, project, from, to, entries, hours}`,
  `time_approved {entries, hours}`, `time_rejected {item, date}`.
- `title` / `body` eskisi gibi Türkçe yedek olarak yazılır (API istemcileri,
  eski satırlar).
- E-posta: `renderNote(locale, kind, title, body, params)` okuyucunun
  diliyle (tr / en; başka dil → tr) başlık ve gövdeyi yazar: tarih
  15.01.2027 / 15/01/2027, ondalık ayırıcı, yüzde %40 / 40%, varsayılan pano
  sütun adları İngilizcede çevrilir, bütçe seviyesi "Alarm eşiği" /
  "Alert threshold".
- Web: `noteText.ts` aynı kuralla `t()` sözlüğünü kullanır.
- Kullanıcının yazdığı metin (yorum, yardım talebi, ret gerekçesi) asla
  çevrilmez.
- Yeni bir sistem bildirimi = `note.params` + `renderNote` ve `noteText`
  içinde bir dal + `en.ts` girdisi.

## Sonuçlar

- Eski bildirimler (params yok) eskisi gibi görünür; zaman özetleri web'de
  zaten çevriliyordu.
- Hata mesajları (apperr) İngilizce kalır; içe aktarma notları kodla
  çevrilir (ADR 0037).
