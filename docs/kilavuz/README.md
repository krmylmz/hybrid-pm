# Hybrid PM kullanım kılavuzu

Hybrid PM, çevik (Agile) ve klasik (Waterfall) proje yönetimini tek yerde toplar: iş listesi, Gantt, sprint, zaman girişi, bütçe, hakediş ve kapasite aynı veriyi kullanır. Ekran görüntüleri demo verisinden alınmıştır; kişi, proje ve tutarlar gerçek değildir.

Bu sürüm 27 Aralık 2026 tarihli programı anlatır.

## Bölümler

1. Başlangıç (bu sayfa)
2. [Günlük kullanım](2-gunluk-kullanim.md)
3. [Proje planlama](3-proje-planlama.md)
4. [Bütçe ve onaylar](4-butce-ve-onaylar.md)
5. [Portföy ve raporlar](5-portfoy-ve-raporlar.md)
6. [Yönetici ayarları](6-yonetici-ayarlari.md)
7. [Sorun giderme](7-sorun-giderme.md)

## Nereden başlamalı?

| Siz kimsiniz? | Önce okuyun | Sonra |
| --- | --- | --- |
| Ekip üyesi | [2. Günlük kullanım](2-gunluk-kullanim.md) | [3. bölümde](3-proje-planlama.md) Backlog ve Board |
| Proje yöneticisi | [3. Proje planlama](3-proje-planlama.md) | [4. Bütçe ve onaylar](4-butce-ve-onaylar.md) |
| Program ya da portföy yöneticisi | [5. Portföy ve raporlar](5-portfoy-ve-raporlar.md) | [4. bölümde](4-butce-ve-onaylar.md) onaylar |
| PMO, finans | [4. Bütçe ve onaylar](4-butce-ve-onaylar.md) | [5. Portföy ve raporlar](5-portfoy-ve-raporlar.md) |
| Sistem yöneticisi | [6. Yönetici ayarları](6-yonetici-ayarlari.md) (ilk kurulum sırası) | [7. Sorun giderme](7-sorun-giderme.md) |

## Giriş yapma

1. Programın adresini tarayıcıda açın.
2. **Organizasyon** alanına kurumunuzun kısa adını yazın. Bilmiyorsanız yöneticinize sorun.
3. E-postanızı ya da kullanıcı adınızı ve parolanızı girip **Giriş yap**’a basın.

Dil, giriş kutusunun altından Türkçe ya da İngilizce seçilir.

![Giriş ekranı](img/giris.png)

### İlk giriş

- **Davet e-postası aldıysanız:** bağlantıyı açın, adınızı ve parolanızı girip **Daveti kabul et**’e basın. Bağlantı 7 gün geçerlidir ve bir kez kullanılır.
- **Yönetici size parola verdiyse:** o parolayla girin. Program ilk girişte yeni parolanızı seçmenizi isteyebilir.
- **Parolanızı unuttuysanız:** **Parolamı unuttum**’a basın. E-postayla gelen bağlantı 1 saat geçerlidir. E-posta gelmezse yönetici parolanızı sıfırlayabilir.

Parola en az 10 karakter olmalıdır.

## Ekran düzeni

Sol menüde rolünüzün izin verdiği ekranlar görünür.

| Menü | Ne için |
| --- | --- |
| İşlerim | Size atanan işler, zaman çizelgesi, onaylar, izinler, seyahatler |
| Projeler | Proje listesi ve proje sayfaları |
| Portföy | Portföy ve programlar, çok projeli Gantt |
| Takvim | Kim hangi projede, izinde, seyahatte ya da boş |
| Yardım havuzu | Takılan ekip arkadaşlarının destek istekleri |
| Kaynaklar | Kişiler, maliyet oranları, kapasite, çalışma takvimleri |
| Raporlar | Proje durumu, efor, kaynak kullanımı, seyahat, yardım talepleri |
| Ayarlar | Hesabınız ve organizasyon ayarları |

Menüdeki kırmızı sayılar bekleyen işleri gösterir: **İşlerim**’de onayınızı bekleyen kayıtlar, **Yardım havuzu**’nda açık talepler. Sağ üstteki zil bildirimlerinizi açar.

Bir projeyi açınca üstte sekmeler görünür: Özet, Künye, Liste, Gantt, Backlog, Board, Sprintler, Maliyet, Bütçe, Seyahat, Kazanılmış değer, Hakediş, Onaylar, Ekip, İçe / dışa aktar. Yetkiniz olmayan sekmeler gizlenir.

## Kim ne yapabilir?

Yetkiniz iki şeyin birleşimidir: kurumdaki **rolünüz** (hangi ekran ve işlevler) ve projedeki **proje rolünüz** (o projede ne yapabileceğiniz).

### Kurum rolleri

Yeni bir kurum aşağıdaki altı hazır rolle başlar. Yönetici bunları değiştirebilir ya da yeni rol ekleyebilir; sizin kurumunuzda farklı olabilir.

| Rol | Neler yapar |
| --- | --- |
| Yönetici | Her şey: kullanıcılar, roller, bütün projeler, kapalı ayı yeniden açma |
| PMO | Bütün projeleri yönetir; portföy, kaynak, maliyet oranı, takvim, döviz kuru ve onay kurallarını tanımlar; bütün onayları verebilir; ayı kapatır |
| Proje yöneticisi | Proje açar; yalnızca atandığı projeleri yönetir |
| Üye | Ekibinde olduğu projelerde iş düzenler, zaman girer |
| İzleyici | Ekibinde olduğu projeleri yalnızca okur |
| Misafir | İzleyici gibi salt okunur; ekip takvimini ve kullanıcı listesini görmez |

### Proje rolleri

Proje rolü, projenin **Ekip** sekmesinde verilir. Yönetici ve PMO dışındakiler yalnızca ekibinde oldukları ya da portföy / program yöneticisi olarak bağlı oldukları projeleri görür.

| İşlem | Proje yöneticisi | Üye | İzleyici |
| --- | --- | --- | --- |
| Projeyi görme | Evet | Evet | Evet |
| İş ekleme, düzenleme, board’da taşıma | Evet | Evet | Hayır |
| Bağımlılık ve planlı saat ataması | Evet | Evet | Hayır |
| Projeye zaman girme | Evet | Evet | Hayır |
| Planı kaydetme, baseline alma | Evet | Hayır | Hayır |
| Sprint açma, başlatma, kapatma | Evet | Hayır | Hayır |
| Künye, ekip, bütçe, seyahat planı | Evet | Hayır | Hayır |
| Hakediş sekmesi | Evet | Hayır | Hayır |
| Dosyadan içe aktarma | Evet | Hayır | Hayır |

Hakediş sekmesini, projenin hakedişlerini onaylayan kişiler de görür.

### Portföy ve program yöneticileri

Bir portföyün ya da programın yöneticisi, altındaki bütün projelerde proje yöneticisi haklarına sahiptir; ekipte olması gerekmez. Başka projelerde bu hakkı yoktur. Proje yöneticisi istenen sayıda projeye atanabilir ve yalnızca onları düzenler.

## Temel kavramlar

Bütün işler tek bir ağaçta durur. Tipler amaçlarına göre seçilir:

| Tip | Kullanım |
| --- | --- |
| Faz | Klasik planın ana bölümü (Analiz, Test) |
| Epic, Feature | Çevik tarafın büyük başlıkları |
| Story, Görev, Bug | Yapılacak iş; backlog’a ve sprint’e girer |
| Subtask | Bir işin alt adımı; üst işiyle birlikte sprint’e girer |
| Milestone | Süresi sıfır olan kilometre taşı; altına iş eklenemez |

Metodoloji (Hibrit, Waterfall, Agile) projenin çalışma biçimini belirtir; sekmeler hepsinde aynıdır. Aynı projede fazlar Gantt’ta planlanırken işleri sprint’lerle yürütebilirsiniz.

- **Story point ve saat ayrı tutulur.** Program birini diğerine çevirmez.
- **Baseline**, planın o andaki kopyasıdır. Sonradan sapmayı görmek için alınır.
- **Kaynak**, bir kişinin maliyet ve kapasite kaydıdır. Kullanıcı hesabından ayrıdır, ama ona bağlanabilir.
