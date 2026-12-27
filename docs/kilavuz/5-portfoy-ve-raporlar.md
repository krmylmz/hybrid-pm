# Portföy, kaynaklar ve raporlar

Bu bölüm birden çok projeyi birlikte izleyenler içindir: portföy yapısı, kişilerin yükü ve raporlar.

## Portföy ve programlar

Portföy en üst gruptur; program bir portföyün ya da başka bir programın altında durur; proje ikisine de bağlanabilir.

![Portföy ekranı](img/portfoy.png)

1. **Portföy** ekranında türü, adı, program için üstünü ve isterseniz yöneticisini seçip **Ekle**’ye basın.
2. **Projelerin yeri** tablosunda her projenin portföyünü ya da programını seçin.
3. Aynı tabloda **+ Yönetici ekle** ile projeye yönetici atayın.

Tanımlama yetkisi başlangıçta Yönetici ve PMO’dadır. Altında program ya da proje olan bir portföy silinemez; önce onları taşıyın.

### Çok projeli Gantt

Aynı ekranın altında kapsamı (bir portföy, program ya da seçtiğiniz projeler) belirleyin. Projelerin güncel planları ve aralarındaki bağlantılar birlikte görünür. Bu görünüm salt okunurdur; planı projenin kendi Gantt’ında değiştirin. Başlangıç tarihi olmayan proje görünmez.

## Kaynaklar ve maliyet oranları

**Kaynaklar** ekranında kişiler ve genel kaynaklar (örneğin taşeron ekip) tutulur.

1. Kullanıcıyı seçin ya da genel kaynak için adını yazın; rol ve departmanı girip **Kaynak ekle**’ye basın.
2. **Düzenle** ile günlük kapasiteyi ayarlayın.
3. **Maliyet oranları** bölümünde kişiye ya da role saatlik maliyet, para birimi ve geçerlilik tarihi verin.

Aynı kişi ya da rol için dönemler çakışamaz. Oran değişince eski zaman kayıtlarının maliyeti değişmez. Oranları yalnızca kaynak yönetme yetkisi olanlar görür.

## Kapasite

**Kaynaklar > Kapasite** haftalık yükü yüzde olarak gösterir. Kapasite, çalışma takviminden izinler düşülerek bulunur. Yük, işlere atanan saatlerin iş günlerine eşit dağıtılmasıyla hesaplanır.

![Kapasite ısı haritası](img/kapasite.png)

| Renk | Yük |
| --- | --- |
| Mavi | %70’in altı, yer var |
| Yeşil | %70–100, uygun |
| Sarı | %100–120, sınırda |
| Kırmızı | %120’nin üstü, işleri dağıtın |

Hücrede yüzde yerine saat görünüyorsa kişinin o hafta kapasitesi yoktur (izin ya da tatil), ama işi vardır. Tarihi olmayan işler “Tarihsiz” sütunundadır. Bütün kişileri görmek için “Tüm efor ve kapasite” yetkisi gerekir; diğerleri yalnızca kendi satırını görür.

## Çalışma takvimleri

**Kaynaklar > Takvim tanımları**’nda çalışma günleri, günlük saat ve tatiller tanımlanır. Bir takvim varsayılandır; projeler ve kişiler başka bir takvime bağlanabilir.

![Takvim tanımları, yıl görünümü](img/takvimtanim.png)

- **… resmî tatillerini ekle** düğmesi Türkiye ve Güney Kore’nin sabit tarihli tatillerini ekler.
- Ramazan ve Kurban Bayramı gibi her yıl değişen günleri elle girin: takvimde güne tıklayın, birden çok gün için son güne Shift ile tıklayın.
- Arife gibi yarım günler için **Çalışma günü** seçip saati yazın.

## Raporlar

| Rapor | Hangi soruyu yanıtlar? |
| --- | --- |
| Proje durumu | Hangi proje geride, bütçesini aşıyor ya da riskli? |
| Efor | Kim, hangi projede, ne kadar saat harcadı? Üç düzeye kadar gruplanır |
| Kaynak kullanımı | Kim aşırı ya da az yüklü? |
| Seyahat | Seyahat bütçesinden ne kaldı; kim, nerede, ne zaman? |
| Yardım talepleri | Ekip nerede takılıyor, ne kadar sürede çözülüyor? |

![Proje durumu raporu](img/rapor.png)

Raporlar yalnızca görebildiğiniz projeleri kapsar. Efor raporunda proje yöneticisi yönettiği projeleri ve kendi kayıtlarını, üye yalnızca kendi kayıtlarını görür.

### Yazdırma, PDF ve Excel

- **Yazdır** bir önizleme açar. Kâğıdı, yönü, başlığı ve notu seçip **Yazdır / PDF**’e basın; tarayıcının penceresinde PDF olarak da kaydedebilirsiniz.
- **Excel’e aktar** ekranda gördüğünüz tabloyu indirir.

![Yazdırma önizlemesi](img/yazdir.png)

---

[← Bütçe ve onaylar](4-butce-ve-onaylar.md) · [Bölümler](README.md) · [Yönetici ayarları →](6-yonetici-ayarlari.md)
