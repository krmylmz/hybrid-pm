# ADR 0051 — Ekip takvimi ve takvim tanımları

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-27

## Bağlam

RAYS: solda ekip listesi, sütunlarda günler olan bir takvim; hücrede kişinin
hangi projede olduğu, projede değilse boş, izindeyse izinli görünsün. Günlük,
haftalık, aylık, 3 aylık ve yıllık görünüm. "Kaynaklar" altındaki "Takvimler"
sekmesinin adı "Takvim tanımları" olsun ve ekranı yenilensin.

Kapasite ekranı (ADR 0025) kişi × hafta yüzde gösterir; hangi gün hangi
projede sorusuna yanıt vermez.

## Karar

- Ana menüde yeni **Takvim** ekranı, `GET /team-calendar?from=&to=` (en çok
  371 gün). Hesap saf fonksiyonda (`teamRow`); yanıt gün gün değil, aynı
  içerikli günlerin aralıkları olarak döner (`bars`, `absences`).
- **Dolu gün**: kaynak ataması olan işler ve kişinin sorumlusu olduğu
  (ataması olmayan) en alt düzey işler; işin kaydedilmiş başlangıç–bitiş
  tarihleri arasındaki, proje takvimine göre iş günleri. Saat yalnızca
  atamadan gelir ve eşit dağıtılır (kapasiteyle aynı).
- **Öncelik**: kişinin çalışmadığı gün (`off`), tatil (`holiday`) ya da tam gün
  izin (`leave`) o günün işini gizler; iş planlıysa `planned` ile işaretlenir.
  Kısmi izinde iş görünmeye devam eder. Yeni bir devamsızlık türü (ör. iş
  seyahati) `absences.kind` değerine eklenir.
- **Kim kimi görür**: `reports.all` ya da `project.all` herkesi; `users.view`
  olanlar kendini ve gördüğü projelerin üyelerini / atananlarını; diğerleri
  yalnızca kendini. Görülemeyen (ya da engelli) proje adsız döner ve "Başka
  proje" yazılır. İzin türü yalnızca kişinin kendisine ve
  `calendars.manage` yetkisine görünür (hastalık bilgisi gizli kalır).
- Yeni ekran yetkisi `screen.calendar`; geçiş 0029, kaynak ekranını ve
  kullanıcı listesini gören rollere verir. Misafir rolüne verilmez.
- Kapatılmış hesapların kaynakları listelenmez.
- Web: `TeamCalendar.tsx`. Gün ve haftada hücre içeriği yazıyla; ay ve üstünde
  proje başına çubuk. Yıl görünümünde çubuklar hafta sonu ve tatili atlar.
  3 aylık görünüm seçili aydan başlar.
- `CalendarDefinitions.tsx` (eski `Calendars.tsx`): takvim kartları, yıl
  görünümünde güne ya da aralığa tıklayarak tatil / kısa gün / ek çalışma günü,
  üst takvimden gelen günler, kullanan projeler ve kişiler. API değişmedi.

## Varsayımlar ve sınırlar

- Takvim plandır; girilen zaman (timesheet) gösterilmez.
- Tarihi olmayan işler ve arşivli projeler görünmez.
- En çok 500 kaynak. İş başlıkları yalnızca 31 güne kadar olan aralıkta gelir.
