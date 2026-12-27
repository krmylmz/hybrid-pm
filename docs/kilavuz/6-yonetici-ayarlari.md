# Yönetici ayarları

Bu bölüm sistem yöneticisi ve PMO içindir. **Ayarlar** ekranında yalnızca yetkiniz olan başlıklar görünür.

## İlk kurulum sırası

İlk projeden önce aşağıdaki sırayı izleyin; sonraki adımlar öncekilere dayanır.

1. **Roller:** hazır altı rolü gözden geçirin, gerekiyorsa değiştirin.
2. **Kullanıcılar:** kişileri davet edin.
3. **Çalışma takvimi:** varsayılan takvimi ve bu yılın tatillerini girin (Kaynaklar > Takvim tanımları).
4. **Kaynaklar ve maliyet oranları:** kişileri kaynağa bağlayın, rol oranlarını girin (Kaynaklar).
5. **Döviz kurları:** farklı para birimi kullanılacaksa kurları girin.
6. **Portföy ve programlar:** yöneticileriyle tanımlayın (Portföy).
7. **Onay kuralları ve zaman politikası:** kim neyi onaylar, ay ne zaman kapanır.
8. **Hakediş şablonları ve harcırah:** kullanacaksanız.

## Kullanıcılar

**Davet etmek için** e-posta, ad ve rol girip **Davet et**’e basın. Davet 7 gün geçerlidir; **Daveti yeniden gönder** ile yenilenir.

![Kullanıcılar ekranı](img/kullanicilar.png)

| Durum | Ne yapmalı |
| --- | --- |
| Kişi davet e-postasına dönmedi | **Parola belirle**: kullanıcı adı ve parola oluşturun, kişiye iletin. Parola yalnızca bir kez görünür |
| Parolasını unuttu | **Parolayı sıfırla** |
| İşten ayrıldı | **Engelle**: oturumları kapanır, giremez. Kayıtları silinmez |
| Yalnızca bir projeyi görmemeli | Projenin **Ekip** sekmesinde **Projede engelle** |

**İlk girişte değiştirsin** işaretliyse kişi kendi parolasını seçmeden devam edemez.

## Roller ve yetkiler

Her sütun bir rol, her satır bir yetkidir. Kutuyu işaretleyince değişiklik o roldeki herkese hemen uygulanır.

![Roller ve yetkiler tablosu](img/roller.png)

- **Rol eklemek için** adını yazın, isterseniz var olan bir rolden yetkileri kopyalayın.
- **Rol silerken** o roldeki kullanıcıların taşınacağı rolü seçersiniz.
- “Veri değiştirme” kapalıysa rol her yerde salt okunurdur.
- En az bir aktif kullanıcı hem kullanıcıları hem rolleri yönetebilmelidir; program son kişinin yetkisini kaldırmanıza izin vermez.

> ⚠️ Hazır rollerin hepsi, İzleyici ve Misafir dahil, bütçe, maliyet ve seyahat sekmelerini görebilir. Müşteriye Misafir hesabı açmadan önce bu yetkileri kaldırın.

## Onay kuralları

Yedi adımın her biri için onaylayacak kademeleri işaretleyin. Buradaki kural kurumun varsayılanıdır; proje kendi kuralını **Onaylar** sekmesinde alabilir ve **Varsayılana dön** ile geri dönebilir. Bir adım program ya da portföy yöneticisine gidiyorsa projeyi başka portföye yalnızca portföy tanımlama yetkisi olanlar taşıyabilir. Adımların listesi [4. bölümdedir](4-butce-ve-onaylar.md).

![Kurumun onay kuralları (demo kurumunda fazla mesai PMO'ya verilmiş)](img/onaykurallari.png)

## Zaman politikası

- **Otomatik ay kapanışı:** ayın 1–28 arası bir gününü seçin; önceki ay o gün kapanır. Onaylanmamış kayıtlar olduğu gibi kilitlenir, bu yüzden ekibe süreyi önceden bildirin.
- **Fazla mesai kuralları:** normal gün saati, maliyet çarpanı (1–5) ve hafta sonu / tatil saatlerinin fazla mesai sayılıp sayılmayacağı. Değişiklik yalnızca sonra girilen kayıtlara uygulanır.
- **Aylar:** her ayın durumunu görün, kapatın ya da gerekçeyle yeniden açın.

![Zaman politikası](img/zamanpol.png)

## Hakediş şablonları, kurlar ve harcırah

**Hakediş şablonları:** her satır bir hakedişin adı, türü, oranı ve sözleşme dönemindeki yeridir (0 = başı, 100 = sonu). Şablonu değiştirmek ya da silmek daha önce planlanan hakedişleri etkilemez.

**Döviz kurları** elle girilir. Hesaplar ilgili günün, yoksa ondan önceki en yakın günün kurunu kullanır. Ters kur ayrıca gerekmez: 1 EUR = 36 TRY girmek iki yön için de yeterlidir. Kur yoksa tutar çevrilmez ve uyarı çıkar.

**Harcırah:** ülke başına günlük tutar. Seyahat planı aktifleşene kadar tablodaki değişikliği izler, aktifleştiği gün tutar sabitlenir.

## API erişimi

Başka programların Hybrid PM’e bağlanması için **API erişimi**’nden token oluşturun. Token sahibinin yetkileriyle çalışır; **Okuma** kapsamı veri değiştiremez. Token yalnızca oluşturulduğunda görünür, hemen saklayın. Kişiye bağlı olmayan bağlantılar için servis hesabı açın. Kullanılmayan token’ı **İptal et** ile kapatın.

---

[← Portföy ve raporlar](5-portfoy-ve-raporlar.md) · [Bölümler](README.md) · [Sorun giderme →](7-sorun-giderme.md)
