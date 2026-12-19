// Client for the inbox API in backend/internal/inbox.

const baseURL = 'http://127.0.0.1:8080/inbox'

export type Manager = {
  id: string
  name: string
}

export type Inquiry = {
  id: string
  reference: string
  tenant_id: string
  tenant_name: string
  category: 'repair' | 'general_info' | 'emergency' | '' // empty when not categorized
  status: 'bot_handling' | 'needs_manager' | 'waiting_on_tenant' | 'resolved'
  handled_by: 'bot' | 'manager' // who answers the tenant
  // empty if never escalated; kept after the manager has answered
  escalation_reason: 'bot_asked' | 'tenant_asked' | 'emergency' | 'llm_unavailable' | 'reply_unavailable' | ''
  created_at: string
  last_message_at: string
}

export type Message = {
  id: string
  author: 'tenant' | 'bot' | 'manager' | 'system'
  body: string
  created_at: string
}

export type MaintenanceCase = {
  id: string
  tenant_name: string
  description: string
  status: 'open' | 'scheduled' | 'cancelled' | 'done'
  scheduled_for: string | null // YYYY-MM-DD, null until a visit is scheduled
}

export type InquiryDetail = Inquiry & {
  messages: Message[] // oldest first
  maintenance_case: MaintenanceCase | null
}

// NotFoundError means the inquiry or the case doesn't exist or belongs to another
// manager's tenant. The API doesn't tell which.
export class NotFoundError extends Error {}

// ConflictError means the inquiry has a message that the page hasn't shown yet.
export class ConflictError extends Error {}

export function listManagers(): Promise<Manager[]> {
  return request('/managers')
}

// listInquiries returns the inquiries of the manager's tenants: those that need
// the manager first, emergencies before others, and resolved ones last. Within
// these, they are sorted by latest message.
export function listInquiries(managerID: string): Promise<Inquiry[]> {
  return request('/inquiries', { headers: { 'X-Manager-ID': managerID } })
}

export function getInquiry(managerID: string, inquiryID: string): Promise<InquiryDetail> {
  return request(`/inquiries/${encodeURIComponent(inquiryID)}`, { headers: { 'X-Manager-ID': managerID } })
}

// resolveInquiry closes the inquiry as the page shows it. It throws a
// ConflictError if there is a later message.
export function resolveInquiry(managerID: string, inquiry: Inquiry): Promise<void> {
  return request(`/inquiries/${encodeURIComponent(inquiry.id)}`, {
    method: 'PATCH',
    headers: { 'X-Manager-ID': managerID, 'Content-Type': 'application/json' },
    body: JSON.stringify({ status: 'resolved', last_message_at: inquiry.last_message_at }),
  })
}

// sendReply sends the manager's message to the tenant and returns it as saved. The
// manager then handles the inquiry instead of the bot. If the API reports an error,
// nothing was saved.
export function sendReply(managerID: string, inquiryID: string, text: string): Promise<Message> {
  return request(`/inquiries/${encodeURIComponent(inquiryID)}/reply`, {
    method: 'POST',
    headers: { 'X-Manager-ID': managerID, 'Content-Type': 'application/json' },
    body: JSON.stringify({ text }),
  })
}

// listMaintenanceCases returns the cases of the manager's tenants: open ones first,
// then scheduled ones by date, then the closed ones.
export function listMaintenanceCases(managerID: string): Promise<MaintenanceCase[]> {
  return request('/maintenance-cases', { headers: { 'X-Manager-ID': managerID } })
}

// updateMaintenanceCase sets the case's status, with a date only if it is
// scheduled. The tenant gets a message, unless the date is in the past. If
// notification_failed is true, the case is saved but the message was not sent.
// Closing a case also resolves its inquiry, unless it needs the manager.
export function updateMaintenanceCase(
  managerID: string,
  caseID: string,
  status: Exclude<MaintenanceCase['status'], 'open'>,
  scheduledFor: string | null,
): Promise<MaintenanceCase & { notification_failed: boolean }> {
  return request(`/maintenance-cases/${encodeURIComponent(caseID)}`, {
    method: 'PATCH',
    headers: { 'X-Manager-ID': managerID, 'Content-Type': 'application/json' },
    body: JSON.stringify({ status, scheduled_for: scheduledFor }),
  })
}

// request returns the response's JSON, or undefined if it has no content.
async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(baseURL + path, init)
  if (response.status === 404) {
    throw new NotFoundError(`${path}: not found`)
  }
  if (response.status === 409) {
    throw new ConflictError(`${path}: conflict`)
  }
  if (!response.ok) {
    throw new Error(`${path}: ${response.status}`)
  }
  if (response.status === 204) {
    return undefined as T
  }
  return response.json()
}
