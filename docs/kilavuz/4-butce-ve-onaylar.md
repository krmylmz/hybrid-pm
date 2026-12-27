# Bütçe, hakediş ve onaylar

Para tarafı üç rakamı karşılaştırır: **bütçe** (izin verilen), **planlanan** (atanan saat × maliyet oranı) ve **gerçekleşen** (onaylı saatlerin maliyeti ve girilen giderler). Onaylanmamış saat gerçekleşene girmez.

## Maliyet

**Maliyet** sekmesinde her işin planlanan saati ve maliyeti görünür. Bir işin **Atamalar** bağlantısından kaynağı seçip planlanan saati girin, **Ata / güncelle**’ye basın.

Oran, önce kişinin kendi maliyet oranından, yoksa rolünün oranından gelir. Oran ya da döviz kuru yoksa tutar boş kalır ve ⚠ uyarısı çıkar; toplam eksiktir.

## Bütçe

**Bütçe** sekmesinde proje yöneticisi kalemleri yönetir.

1. **Kalem ekle** bölümünde kapsamı seçin: proje geneli ya da bir faz.
2. Türü seçin: İşçilik, İşçilik dışı ya da seyahat başlıklarından biri.
3. Ad, tutar, para birimi ve isterseniz saat girip **Ekle**’ye basın.

![Bütçe sekmesi](img/butce.png)

Uyarı ve aşım eşikleri proje başına ayarlanır; yeni projede %90 ve %100’dür. Eşik aşılınca durum değişir ve proje yöneticilerine bildirim gider.

### Bütçe değişikliğinin onayı

Kalem eklemek, artırmak, azaltmak ya da silmek onay kuralına bağlıdır. O adımı siz onaylayabiliyorsanız değişiklik hemen uygulanır. Değilse onaya gider ve **onaylanana kadar bütçe değişmez**. Bekleyen değişikliği **Onaylar** sekmesinden izleyebilir ya da geri çekebilirsiniz. Bir kalemin aynı anda tek bekleyen değişikliği olur.

## Kazanılmış değer

Bu sekme, harcanan parayla yapılan işi karşılaştırır. Önce atamaları yapılmış bir planla baseline alınmış olmalıdır.

![Kazanılmış değer göstergeleri ve S-eğrisi](img/ev.png)

| Gösterge | Nasıl okunur |
| --- | --- |
| PV | Bugüne kadar yapılması planlanan işin değeri |
| EV | Gerçekten yapılan işin değeri |
| AC | Onaylı zaman girişlerinin maliyeti |
| SPI | 1’in altındaysa proje gecikmede |
| CPI | 1’in altındaysa proje bütçe aşımında |
| EAC | Tahmini bitiş maliyeti |

Doğru sonuç için işlerin **tamamlanma yüzdesini** güncel tutun. Yüzde girilmemişse durumu `done` olan iş %100, diğerleri %0 sayılır.

## Hakediş

Hakediş, sözleşme bedelinin müşteriye faturalanan bölümüdür.

![Hakediş sekmesi: sözleşme ve bugünkü durum](img/hakedis.png)

1. **Hakediş** sekmesinde sözleşme bedelini, adam-günü, hedef adam-gün maliyetini, diğer maliyetleri ve sözleşme dönemini girin.
2. **Şablondan planla** ile hazır bir ödeme planı uygulayın ya da hakedişleri tek tek ekleyin (avans, ara hakediş, final). Toplam %100’ü geçemez.
3. Lisans, donanım, taşeron gibi harcamaları **Diğer gerçekleşen maliyetler** bölümüne girin.
4. Tarihi gelen hakediş için faturalanan, kazanılan ve maliyeti karşılaştırın; sonra onaylayan kişi **Onayla**’ya basar.

> ⚠️ Hakediş onayı geri alınamaz. O tarihe kadarki zaman ve maliyet kayıtları kalıcı olarak kapanır. Onaylanmamış saat varsa program uyarır; yine de onaylarsanız o saatler maliyete girmez.

Hakedişler tarih sırasıyla ve tarihi gelince onaylanır.

## İş seyahatleri

Seyahat bütçesi, Bütçe sekmesindeki altı seyahat başlığından gelir: bilet, konaklama, harcırah, araç kiralama, vize başvurusu, diğer.

![Seyahat sekmesi](img/seyahat.png)

1. **Seyahat** sekmesinde **Seyahat planla**’ya basın; amaç, şehir, ülke, tarih ve gidecek kişileri girin. Kişiler projenin ekibinde olmalıdır.
2. Kişi başına tahmini gideri yazın. Harcırah, ülke için tanımlıysa tablodan gelir.
3. **Taslak olarak kaydet**, sonra **Kişiye gönder**’e basın.
4. Kişi kabul edince **Aktifleştir**’e basın. Bütçe yetmiyorsa uyarı çıkar; isterseniz yine de aktifleştirebilirsiniz.
5. Gerçek giderleri aynı satıra girin; seyahat bitince **Tamamla**’ya basın.

| Durum | Bütçeye etkisi |
| --- | --- |
| Taslak | Yok; yalnızca yöneticiler görür |
| Yanıt bekliyor, Onaylandı | “Sırada” olarak görünür, kalanı azaltmaz |
| Aktif | Tahmin “Ayrılmış” olur ve kalandan düşer |
| Tamamlandı | Girilen giderler gerçekleşene yazılır |
| İptal | Ayrılan tutar serbest kalır |

Yer ya da tarih değişirse kişinin yeniden onaylaması gerekir. İsterseniz projeye toplam seyahat günü sınırı koyabilirsiniz.

## Onay verme

Onayınızı bekleyen her şey **İşlerim > Onaylar**’dadır: bütçe değişiklikleri, tarihi gelmiş hakedişler ve zaman kayıtları.

![Onaylar: bütçe değişiklikleri, hakedişler ve zaman](img/onaylar.png)

- **Zaman:** kayıtları seçip **Seçilenleri onayla**’ya basın. Reddetmek için gerekçe yazmanız gerekir. “FM” işareti fazla mesai demektir.
- **Bütçe:** önceki ve sonraki tutarı karşılaştırıp onaylayın ya da gerekçeyle reddedin.
- **Hakediş:** **İncele ve onayla** ile rakamlara bakıp onaylayın.

Kendi zamanınızı onaylayamazsınız; bunun için ayrı bir yetki gerekir.

### Kim neyi onaylar?

Yedi onay adımı vardır. Kurumun varsayılan kuralı **Ayarlar > Onay kuralları**’nda durur; her projenin **Onaylar** sekmesinde o projeye özel değiştirilebilir. Aynı sekmedeki “Şu an kim onaylar” sütunu kişileri adıyla gösterir.

| Adım | Başlangıç ayarı |
| --- | --- |
| Zaman onayı | Proje yöneticisi |
| Fazla mesai onayı | Proje yöneticisi |
| Bütçe tanımlama, artırma, azaltma | Proje yöneticisi |
| Hakediş onayı | Yetkili rol (PMO) |
| Dönem kapama | Yetkili rol (PMO) |

Her adım için proje, program, portföy yöneticisi ve yetkili rol arasından bir ya da birkaçı seçilir. Seçilenlerden **birinin** onayı yeterlidir; sıralı onay yoktur. Yetkili roldekiler her projede onaylayabilir. Seçilen kademede kimse yoksa iş onlara gider.

## Ay kapanışı

Biten bir ay kapatılınca o aya zaman girilemez, kayıtlar değiştirilemez ve onaylanamaz.

| Kapanış | Nerede | Kapsam |
| --- | --- | --- |
| Proje | Projenin **Onaylar** sekmesi | Yalnızca o proje |
| Kurum | **Ayarlar > Zaman politikası** | Bütün projeler |

![Projenin Onaylar sekmesinde dönem kapanışı ve onay kuralları](img/onaylar-proje.png)

Onaylanmamış kayıt varsa program sayısını söyler. **Yine de kapat** derseniz bu kayıtlar olduğu gibi kilitlenir ve maliyete girmez. Kapalı ayı yalnızca “Kapalı ayı açma” yetkisi olan kişi (başlangıçta Yönetici) gerekçe yazarak yeniden açar.

---

[← Proje planlama](3-proje-planlama.md) · [Bölümler](README.md) · [Portföy ve raporlar →](5-portfoy-ve-raporlar.md)
