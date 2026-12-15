# ADR 0009 — Proje seviyesinde roller

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-106 rol tabanlı yetkiyi sistem, portföy ve proje seviyesinde istiyor. Şimdiye
kadar yalnızca sistem rolü vardı (`app_user.role`): izleyici ve misafir salt
okunur, diğerleri kiracıdaki her projeyi görüp değiştirebiliyordu.

## Karar

- Yeni tablo `project_member (project_id, user_id, role)`; proje rolleri
  `pm`, `member`, `viewer`. RLS'li, kullanıcı ya da proje silinince satır gider.
- **Etkin erişim** = sistem rolü + proje rolü:
  - Sistem `admin` ve `pmo`: her projede tam yetki (üyelik gerekmez).
  - Diğerleri yalnızca üyesi oldukları projeleri görür. `pm` → yönetir
    (proje ayarları, ekip, arşiv, zamanlamayı kaydetme), `member` → iş
    öğesi ve bağlantı düzenler, `viewer` → okur.
  - Sistem `viewer` ve `guest` proje rolü ne olursa olsun salt okunur.
- Görülemeyen proje 404 döner (varlığı sızmaz); görülen ama yetki yetmeyen
  işlem 403.
- Proje oluşturma: sistem `admin`, `pmo`, `pm`. Oluşturan ve proje sahibi
  (`owner_id`) otomatik `pm` olur; sahip değiştirilince yeni sahip `pm` eklenir.
- Projede en az bir etkin, yazabilen yönetici kalır; sonuncuyu çıkarmak ya da
  düşürmek 409 `last_project_manager`.
- Kontrol `project.Service` içinde, her sorgu ile aynı `InTenant`
  işleminde yapılır; HTTP katmanındaki sistem rolü kontrolü (salt okunur
  roller) yerinde kalır.
- Göç: mevcut projelerin sahipleri `pm` üye olarak eklenir.

## Sonuçlar

- Dahili kullanımda bir projeyi görmek için ekipte olmak gerekir; PMO ve
  yönetici her şeyi görür. Gerekirse "kiracı içinde herkes okusun" ayarı
  proje ayarlarına eklenebilir.
- Portföy/program seviyesinde roller (portföy yöneticisi alt projeleri
  yönetir) ve özel izin matrisi (FR-107) sonraya kaldı.
