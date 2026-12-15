# ADR 0028 — Bildirim merkezi, izleyiciler ve tercihler

- Durum: Kabul edildi (ilk sürüm: uygulama içi; e-posta gönderimi ve hatırlatıcılar sonraki adım)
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

## Varsayımlar / açık noktalar

- Gerçek zamanlı itme (FR-905, v1) yok; 60 sn yoklama yeterli sayıldı.
- Yorum düzenlemesinde yeni eklenen bahsetmeler bildirim üretmez.
- Toplu backlog taşıma ve sprint işlemleri bildirim üretmez.
- Eski bildirimler silinmez; saklama süresi sonra belirlenecek.
