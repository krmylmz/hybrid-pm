import { useState } from 'react'
import EffortReport from './reports/EffortReport'
import ProjectStatus from './reports/ProjectStatus'
import Utilization from './reports/Utilization'
import TravelReport from './reports/TravelReport'
import HelpReport from './reports/HelpReport'
import { can, type Me } from './api'
import { t } from './i18n'

// Reports (FR-802, FR-804, ADR 0038): one tab per report, each with charts
// above its table. The open tab is remembered per browser.

const TABS = [
  { id: 'projects', label: t('Proje durumu') },
  { id: 'effort', label: t('Efor') },
  { id: 'utilization', label: t('Kaynak kullanımı') },
  { id: 'travel', label: t('Seyahat') },
  { id: 'help', label: t('Yardım talepleri') },
] as const

type TabId = (typeof TABS)[number]['id']
const KEY = 'hpm.reports.tab'

function initial(): TabId {
  try {
    const v = localStorage.getItem(KEY)
    if (TABS.some((x) => x.id === v)) return v as TabId
  } catch {
    // storage blocked
  }
  return 'projects'
}

export default function Reports({ me }: { me: Me }) {
  const [saved, setTab] = useState<TabId>(initial)
  const tabs = TABS.filter((x) => x.id !== 'travel' || can(me, 'tab.travel'))
  const tab = tabs.some((x) => x.id === saved) ? saved : 'projects'
  const pick = (id: TabId) => {
    setTab(id)
    try {
      localStorage.setItem(KEY, id)
    } catch {
      // storage blocked
    }
  }
  return (
    <section className="page">
      <div className="tabs report-tabs" role="tablist">
        {tabs.map((x) => (
          <button key={x.id} role="tab" aria-selected={tab === x.id} className={tab === x.id ? 'active' : ''} onClick={() => pick(x.id)}>
            {x.label}
          </button>
        ))}
      </div>
      <div role="tabpanel">
        {tab === 'projects' && <ProjectStatus />}
        {tab === 'effort' && <EffortReport />}
        {tab === 'utilization' && <Utilization />}
        {tab === 'travel' && <TravelReport />}
        {tab === 'help' && <HelpReport />}
      </div>
    </section>
  )
}
