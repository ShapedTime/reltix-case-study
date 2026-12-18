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
  category: 'repair' | 'general_info' | '' // empty when not categorized
  status: 'bot_handling' | 'needs_manager' | 'waiting_on_tenant' | 'resolved'
  created_at: string
  last_message_at: string
}

export type Message = {
  id: string
  author: 'tenant' | 'bot' | 'manager' | 'system'
  body: string
  created_at: string
}

export type InquiryDetail = Inquiry & {
  messages: Message[] // oldest first
}

// NotFoundError means the inquiry doesn't exist or belongs to another manager's
// tenant. The API doesn't tell which.
export class NotFoundError extends Error {}

export function listManagers(): Promise<Manager[]> {
  return request('/managers')
}

// listInquiries returns the inquiries of the manager's tenants: those that need
// the manager first, then by latest message.
export function listInquiries(managerID: string): Promise<Inquiry[]> {
  return request('/inquiries', { headers: { 'X-Manager-ID': managerID } })
}

export function getInquiry(managerID: string, inquiryID: string): Promise<InquiryDetail> {
  return request(`/inquiries/${encodeURIComponent(inquiryID)}`, { headers: { 'X-Manager-ID': managerID } })
}

// sendReply sends the manager's message to the tenant and returns it as saved. If
// the API reports an error, nothing was saved.
export function sendReply(managerID: string, inquiryID: string, text: string): Promise<Message> {
  return request(`/inquiries/${encodeURIComponent(inquiryID)}/reply`, {
    method: 'POST',
    headers: { 'X-Manager-ID': managerID, 'Content-Type': 'application/json' },
    body: JSON.stringify({ text }),
  })
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(baseURL + path, init)
  if (response.status === 404) {
    throw new NotFoundError(`${path}: not found`)
  }
  if (!response.ok) {
    throw new Error(`${path}: ${response.status}`)
  }
  return response.json()
}
