// goTo opens an İşlerim tab from anywhere (e.g. a notification); the shell
// listens for the event.
export type MyWorkTab = 'list' | 'sheet' | 'approvals' | 'leave'

export function goTo(tab: MyWorkTab) {
  window.dispatchEvent(new CustomEvent('hpm:goto', { detail: tab }))
}
