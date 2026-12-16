import { t, dmy } from './i18n'

// Import log texts (ADR 0037): the server sends a stable code and arguments
// per note; these are the readable sentences and the group titles.

export type ImportNote = { level: 'info' | 'warning'; code: string; item?: string; args?: Record<string, string>; message: string }

const KIND: Record<string, string> = { material: t('Malzeme'), cost: t('Maliyet') }
const CONSTRAINT: Record<string, string> = {
  must_start_on: t('Şu tarihte başlamalı'), must_finish_on: t('Şu tarihte bitmeli'), start_no_earlier_than: t('Şu tarihten önce başlamasın'),
  start_no_later_than: t('En geç şu tarihte başlasın'), finish_no_earlier_than: t('Şu tarihten önce bitmesin'), finish_no_later_than: t('En geç şu tarihte bitsin'),
}

// noteText is the sentence for one note, in the user's language; unknown
// codes fall back to the server's English message.
export function noteText(n: ImportNote): string {
  const a = n.args ?? {}
  switch (n.code) {
    case 'constraint_no_date': return t('"{constraint}" kısıtının tarihi yok; ASAP olarak alındı', { constraint: CONSTRAINT[a.constraint] ?? a.constraint })
    case 'constraint_unknown': return t('Bilinmeyen kısıt kodu {code}; ASAP olarak alındı', a)
    case 'task_unnamed': return t('Görevin adı yok; numarasıyla adlandırıldı')
    case 'percent_invalid': return t('% tamamlanma ({value}) geçersiz; boş bırakıldı', a)
    case 'resource_not_work': return t('{kind} kaynağı alınmadı; yalnızca iş (kişi/rol) kaynakları alınır', { kind: KIND[a.kind] ?? a.kind })
    case 'project_start_set': return t('Projenin başlangıç tarihi dosyadan {date} olarak ayarlandı', { date: dmy(a.date) })
    case 'currency_differs': return t('Dosyanın para birimi ({file}) projeninkinden ({project}) farklı; ücretler {file} olarak kaydedilir', a)
    case 'title_truncated': return t('Başlık 500 karakterden uzun; kısaltıldı')
    case 'outline_skip': return t('Anahat düzeyi {level} bir düzey atlıyor; bir üst düzeye yerleştirildi', a)
    case 'link_missing': return a.uid ? t('Öncül (UID {uid}) dosyada yok; bağlantı alınmadı', a) : t('Bağlı iş {key} dosyada yok; bağlantı alınmadı', a)
    case 'link_parent_child': return t('Kendi üst ya da alt işine bağlantı alınmadı')
    case 'link_invalid': return t('"{pred}" ile bağlantı alınmadı ({reason})', a)
    case 'user_without_resource': return t('İşlerin sorumlusu yapıldı; kullanıcıya bağlı kaynak olmadığından {hours} saatlik plan kaydedilmedi', a)
    case 'person_ambiguous': return t('Birden fazla kullanıcı veya kaynakla eşleşiyor; listeden birini seçin')
    case 'rate_not_applied': return t('Dosyadaki {rate}/saat ücret mevcut kaynağa uygulanmadı; ücretleri değişmedi', a)
    case 'resource_created': return t('Yeni kaynak oluşturuldu')
    case 'rate_created': return t('{from} tarihinden geçerli {rate} {currency}/saat maliyet ücreti eklendi', { ...a, from: dmy(a.from) })
    case 'person_skipped': return t('Eşleşen kullanıcı veya kaynak yok; {items} iş atamasız kaldı', a)
    case 'member_added': return t('Proje ekibine üye olarak eklendi')
    case 'due_date_invalid': return t('Son tarih "{value}" anlaşılamadı; boş bırakıldı', a)
    case 'points_invalid': return t('Story point "{value}" sayı değil; boş bırakıldı', a)
    case 'estimate_invalid': return t('Tahmin "{value}" saniye değil; boş bırakıldı', a)
    case 'parent_missing': return t('Üst iş {ref} dosyada yok; en üst düzeye yerleştirildi', a)
    case 'parent_self': return t('Kendisinin üst işi; en üst düzeye yerleştirildi')
    case 'parent_cycle': return t('Üst iş zinciri döngü yapıyor; en üst düzeye yerleştirildi')
    case 'parent_milestone': return t('Üst işi "{parent}" bir kilometre taşı; en üst düzeye yerleştirildi', a)
    case 'type_unknown': return t('İş tipi "{value}" görev olarak alındı', a)
    case 'priority_unknown': return t('Öncelik "{value}" 3 (orta) olarak alındı', a)
    case 'status_unknown': return t('Durum "{value}", "{column}" sütununa alındı', a)
    case 'columns_ignored': return t('Alınmayan sütunlar: {columns}', a)
    case 'sprints_skipped': return t('Sprintler alınmadı (kapalı); işler backlog\'da kalır')
    case 'sprint_closed': return t('Bu sprint projede kapanmış; {items} işi backlog\'da kalır', a)
    case 'sprint_reused': return t('Sprint projede zaten var; {items} iş bu sprinte eklendi', a)
    case 'sprint_invalid': return t('Geçerli bir sprint adı değil; işleri backlog\'da kalır')
    case 'sprint_created': return t('Planlanan sprint olarak oluşturuldu ({start} – {end}, {items} iş)', { ...a, start: dmy(a.start), end: dmy(a.end) })
    case 'sprint_dates': return t('Jira dışa aktarımında sprint tarihi yok: yeni sprintler {days} günlük ve art arda; tarihleri Backlog ekranından düzeltebilirsiniz', a)
    default: return n.message
  }
}

// GROUP titles a group of notes of one code.
export const GROUP: Record<string, string> = {
  constraint_no_date: t('Tarihsiz kısıtlar'), constraint_unknown: t('Bilinmeyen kısıtlar'), task_unnamed: t('Adsız görevler'), percent_invalid: t('Geçersiz % tamamlanma'),
  resource_not_work: t('Alınmayan malzeme / maliyet kaynakları'), project_start_set: t('Proje başlangıcı'), currency_differs: t('Para birimi'), title_truncated: t('Kısaltılan başlıklar'),
  outline_skip: t('Anahat düzeyi atlayan görevler'), link_missing: t('Dosyada olmayan bağlantılar'), link_parent_child: t('Üst/alt iş bağlantıları'), link_invalid: t('Geçersiz bağlantılar'),
  user_without_resource: t('Kaynağı olmayan kullanıcılar'), person_ambiguous: t('Birden fazla eşleşen kişiler'), rate_not_applied: t('Uygulanmayan ücretler'), resource_created: t('Oluşturulan kaynaklar'),
  rate_created: t('Eklenen ücretler'), person_skipped: t('Atamasız kalan kişiler'), member_added: t('Ekibe eklenenler'), due_date_invalid: t('Anlaşılmayan son tarihler'),
  points_invalid: t('Geçersiz story point'), estimate_invalid: t('Geçersiz tahminler'), parent_missing: t('Dosyada olmayan üst işler'), parent_self: t('Kendisinin üst işi olanlar'),
  parent_cycle: t('Döngülü üst işler'), parent_milestone: t('Kilometre taşı altındaki işler'), type_unknown: t('Bilinmeyen iş tipleri'), priority_unknown: t('Bilinmeyen öncelikler'),
  status_unknown: t('Bilinmeyen durumlar'), columns_ignored: t('Alınmayan sütunlar'), sprints_skipped: t('Sprintler'), sprint_closed: t('Kapanmış sprintler'), sprint_reused: t('Mevcut sprintler'),
  sprint_invalid: t('Geçersiz sprint adları'), sprint_created: t('Oluşturulan sprintler'), sprint_dates: t('Sprint tarihleri'),
}
