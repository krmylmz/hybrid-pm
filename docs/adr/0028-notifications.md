# ADR 0028 — Bildirim merkezi, izleyiciler ve tercihler

- Durum: Kabul edildi (uygulama içi + e-posta, hatırlatıcılar ve bütçe uyarıları)
- Tarih: 2026-12-15

## Bağlam

FR-901 uygulama içi bildirim merkezi, FR-902 e-posta ve kişi bazında tercih,
FR-903 izleyiciler ve @bahsetme, FR-904 son tarih / kilometre taşı
hatırlatıcıları. Yorumlardaki bahsetmeler (ADR 0022) ve bütçe eşikleri
(ADR 0018) şimdiye kadar kimseye haber vermiyordu.

## Karar

- `notification` tablosu: alıcı başına bir satır, değişikliği yapan işlemle
  aynı transaction'da yazılır (ayrı kuyruk yok; Redis yok). Metin dile bağlı
  değildir: `kind` + konu (`"APP-6 Başlık"`) + ayrıntı (yorum özeti, durum
  değişimi, ret nedeni). Arayüz ve e-posta türü okuyucunun dilinde yazar.
- Türler: `mention`, `assigned`, `comment`, `status`, `time_rejected`,
  `deadline_soon`, `milestone_soon`, `budget_threshold` (son üçü hatırlatıcı
  işinde doldurulacak).
- Kim alır: aktif kullanıcı, işlemi yapan değil, projeyi hâlâ görebilen
  (admin/pmo ya da proje üyesi). Erişimi kalkan izleyici sessizce düşer.
- Tetikleyiciler: iş oluştururken/değiştirirken yeni sorumlu → `assigned`;
  durum değişimi → izleyiciler + sorumlu (`status`, kolon adlarıyla);
  yorum → bahsedilenler `mention`, diğer izleyiciler + sorumlu `comment`;
  zaman girişi reddi → girişin sahibi `time_rejected` (nedeniyle).
- İzleyiciler (`watcher`): sorumlu ve yorum yazan otomatik eklenir; okuma
  yetkisi olan herkes `PUT/DELETE /work-items/{ref}/watch` ile izler/bırakır.
- Tercihler (`notification_pref`): tür başına uygulama içi / e-posta. Satır
  yoksa varsayılan: uygulama içi açık; e-posta bahsetme, atama, ret ve
  hatırlatıcılarda açık, yorum ve durumda kapalı. İkisi de kapalıysa satır
  yazılmaz.
- E-posta: satır `email_state = 'pending'` ile yazılır; gönderen işçi sonraki
  PR'da gelir (Postgres tablosu kuyruk görevi görür, `FOR UPDATE SKIP LOCKED`).
- `dedupe_key` (kullanıcı başına tekil): hatırlatıcılar aynı olayı bir kez
  göndersin diye.
- API: `GET /notifications?unread=true&limit=`, `POST /notifications/read`
  (`ids` ya da `all`), `GET/PUT /notification-prefs`,
  `GET /work-items/{ref}/watchers`. Bunlar kişisel olduğu için salt okunur
  roller de yazabilir.
- Arayüz: üst çubukta zil + okunmamış sayısı (60 sn'de bir yoklama), açılır
  liste, tıklayınca iş paneli; Ayarlar'da tercih tablosu; panelde İzle düğmesi.

## Arka plan işleri (ek, 6b)

- Sunucu içinde tek döngü (`Service.RunJobs`, dakikada bir): bekleyen e-postaları
  gönderir, saatte bir hatırlatıcıları ve bütçe uyarılarını üretir. Ayrı işçi
  süreci, Redis ya da River yok; tablo kuyruktur. Birden çok örnek güvenli:
  e-postalar `FOR UPDATE SKIP LOCKED` ile alınır, hatırlatıcılar `dedupe_key`,
  bütçe uyarısı karşılaştır-ve-yaz ile tekildir.
- E-posta: kiracı başına 100'lük parti; hata olursa 5 denemeye kadar bekler,
  sonra `failed`. 72 saatten eski bekleyenler gönderilmez (gecikmiş toplu posta
  olmasın). SMTP olmayan prod'da gönderici çalışmaz, satırlar bekler. Metin
  kullanıcının `locale` değerine göre (tr, en; bilinmeyen = tr), bağlantı
  `PUBLIC_URL`.
- `deadline_soon`: tamamlanmamış, son tarihi bugün ile 2 gün sonrası arasında
  olan işler → sorumlu + izleyiciler. Anahtar `deadline:<iş>:<tarih>`; tarih
  değişince yeniden hatırlatır.
- `milestone_soon`: bitişi 7 gün içinde olan tamamlanmamış kilometre taşları →
  proje pm'leri + izleyiciler + sorumlu.
- `budget_threshold`: proje toplam seviyesi amber ya da kırmızıya çıkınca
  pm'lere (pm yoksa kiracı adminlerine), ayrıntı `red: 200 % / 100 %`.
  Seviye düşerse saklanan seviye de düşer; yeniden yükselince yine haber verir.
- "Bugün" UTC gündür (sprint_day ile aynı).

## Varsayımlar / açık noktalar

- Gerçek zamanlı itme (FR-905, v1) yok; 60 sn yoklama yeterli sayıldı.
- Yorum düzenlemesinde yeni eklenen bahsetmeler bildirim üretmez.
- Toplu backlog taşıma ve sprint işlemleri bildirim üretmez.
- Eski bildirimler silinmez; saklama süresi sonra belirlenecek.
