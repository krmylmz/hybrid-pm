import type { ConstraintType, Dependency } from './api'
import { t } from './i18n'

// Constraint names as MS Project users know them (FR-1004).
export const CONSTRAINT_LABEL: Record<ConstraintType, string> = {
  asap: t('Mümkün olan en erken (ASAP)'), alap: t('Mümkün olan en geç (ALAP)'), must_start_on: t('Şu tarihte başlamalı'), must_finish_on: t('Şu tarihte bitmeli'),
  start_no_earlier_than: t('Şu tarihten önce başlamasın'), start_no_later_than: t('En geç şu tarihte başlasın'), finish_no_earlier_than: t('Şu tarihten önce bitmesin'), finish_no_later_than: t('En geç şu tarihte bitsin'),
}
export const DEP_LABEL: Record<Dependency['type'], string> = { FS: t('Bitiş → Başlangıç (FS)'), SS: t('Başlangıç → Başlangıç (SS)'), FF: t('Bitiş → Bitiş (FF)'), SF: t('Başlangıç → Bitiş (SF)') }
