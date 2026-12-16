# ADR 0039 — El kaldır (yardım talebi havuzu)

- Durum: Kabul edildi
- Tarih: 2026-12-16
- İlgili: FR-901, FR-903, ADR 0022, ADR 0028, ADR 0038
- Gereksinim dokümanında FR kimliği yok (RAYS'in 2026-12-16 isteği).

## Bağlam

RAYS: iş sahipleri takıldıklarında ilgili maddeyi belirterek elini kaldırıp
destek isteyebilmeli; talepler tüm ekibin görebileceği bir havuzda toplanıp
müdahale edilmeyi beklemeli.

## Karar

- `help_request` tablosu (migration 0020, RLS): proje, iş, isteyen, mesaj
  (1-2000), aciliyet `normal | high | blocker`, durum
  `open → in_progress → resolved | cancelled`, yardım eden, kapatan, çözüm
  notu. Kişi ve iş başına tek aktif talep (kısmi benzersiz indeks).
- Kim ne yapar:
  - El kaldırma: işin projesinde yazma yetkisi olan herkes
    (`POST /work-items/{ref}/help-requests`).
  - Havuz: projeyi görebilen herkes (`GET /help-requests?status=active|closed|all
    &project=&since=&item=&mine=`), aciliyet ve yaşa göre sıralı. Menüde
    "Yardım havuzu" ve açık talep rozeti (`GET /help-requests/count`).
  - Üstlenme ("Ben yardım edeyim", `POST .../take`): yazma yetkisi olan,
    isteyen dışındaki herkes; üstlenilmiş talebi başkası devralabilir.
  - Kapatma (`.../resolve` notla, `.../cancel`): isteyen, yardım eden veya
    proje yöneticisi.
- Bildirimler (ADR 0028): el kalkınca projenin pm'lerine ve işin
  izleyicilerine `help_raised` (varsayılan e-posta açık); üstlenilince
  isteyene `help_taken`; çözülünce isteyen ve yardım edene `help_resolved`.
- Her adım `audit_log`'a yazılır; iş panelinin "Geçmiş" sekmesinde görünür.
- İş paneli: üstte "✋ Elini kaldır" düğmesi, işin açık talepleri ve
  eylemleri. Raporlarda "Yardım talepleri" sekmesi (ADR 0038).

## Sonuçlar

- Havuz bir proje içinde herkese açıktır; gizli talep yoktur.
- Aynı kişi aynı iş için kapanmadan ikinci talep açamaz (409
  `help_request_open`).
