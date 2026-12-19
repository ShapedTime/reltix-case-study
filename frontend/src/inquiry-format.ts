// How the pages show the fields of an inquiry and its maintenance case.

import type { Inquiry, MaintenanceCase } from './api'

export const categoryLabels: Record<Inquiry['category'], string> = {
  repair: 'Repair',
  general_info: 'General info',
  emergency: 'Emergency',
  '': 'Not categorized',
}

export const statusLabels: Record<Inquiry['status'], string> = {
  bot_handling: 'Bot handling',
  needs_manager: 'Needs manager',
  waiting_on_tenant: 'Waiting on tenant',
  resolved: 'Resolved',
}

// Why the inquiry went to the manager.
export const escalationReasonLabels: Record<Inquiry['escalation_reason'], string> = {
  emergency: 'Emergency',
  tenant_asked: 'Tenant asked for a person',
  bot_asked: "Bot couldn't help",
  llm_unavailable: 'Bot was unavailable',
  reply_unavailable: "Bot's reply wasn't sent",
  '': '–',
}

export const caseStatusLabels: Record<MaintenanceCase['status'], string> = {
  open: 'Open',
  scheduled: 'Scheduled',
  cancelled: 'Cancelled',
  done: 'Done',
}

// formatDate shows a YYYY-MM-DD date. JavaScript reads it as midnight UTC, so in
// another time zone it could turn into the day before.
export function formatDate(date: string) {
  return new Date(date).toLocaleDateString(undefined, { dateStyle: 'medium', timeZone: 'UTC' })
}

export function formatTime(time: string) {
  return new Date(time).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}
