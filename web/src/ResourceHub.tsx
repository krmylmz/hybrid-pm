import { useState } from 'react'
import type { Me } from './api'
import Calendars from './Calendars'
import Capacity from './Capacity'
import Leaves from './Leaves'
import Resources from './Resources'
import { t } from './i18n'

// "Kaynaklar": resources and rates, capacity heatmap (FR-702), working calendars (FR-404) and, for
// admin / PMO, everyone's leave (FR-701).
export default function ResourceHub({ me }: { me: Me }) {
  const canManage = me.user.role === 'admin' || me.user.role === 'pmo'
  const [tab, setTab] = useState<'resources' | 'capacity' | 'calendars' | 'leaves'>('resources')
  const tabs = [['resources', t('Kaynaklar')], ['capacity', t('Kapasite')], ['calendars', t('Takvimler')], ...(canManage ? [['leaves', t('İzinler')]] : [])] as [typeof tab, string][]
  return (
    <div className="page">
      <div className="tabs" role="tablist">
        {tabs.map(([id, label]) => (
          <button key={id} role="tab" aria-selected={tab === id} className={tab === id ? 'active' : ''} onClick={() => setTab(id)}>
            {label}
          </button>
        ))}
      </div>
      {tab === 'resources' ? <Resources me={me} /> : tab === 'capacity' ? <Capacity me={me} /> : tab === 'calendars' ? <Calendars me={me} /> : <Leaves mine={false} />}
    </div>
  )
}
