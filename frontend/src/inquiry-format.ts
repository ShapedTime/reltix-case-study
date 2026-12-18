// How the pages show an inquiry's fields.

import type { Inquiry } from './api'

export const categoryLabels: Record<Inquiry['category'], string> = {
  repair: 'Repair',
  general_info: 'General info',
  '': 'Not categorized',
}

export const statusLabels: Record<Inquiry['status'], string> = {
  bot_handling: 'Bot handling',
  needs_manager: 'Needs manager',
  waiting_on_tenant: 'Waiting on tenant',
  resolved: 'Resolved',
}

export function formatTime(time: string) {
  return new Date(time).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}
