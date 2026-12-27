// goTo opens an İşlerim tab from anywhere (e.g. a notification); the shell
// listens for the event.
export type MyWorkTab = 'list' | 'sheet' | 'approvals' | 'leave' | 'trips'

export function goTo(tab: MyWorkTab) {
  window.dispatchEvent(new CustomEvent('hpm:goto', { detail: tab }))
}

// goProject opens a project on a tab from anywhere (e.g. a notification).
export type ProjectTarget = { key: string; tab: 'travel' | 'budget' | 'approvals' }

export function goProject(target: ProjectTarget) {
  window.dispatchEvent(new CustomEvent('hpm:project', { detail: target }))
}
