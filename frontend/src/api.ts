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
  category: 'repair' | 'status' | 'general_info' | '' // empty when not categorized
  status: 'bot_handling' | 'needs_manager' | 'waiting_on_tenant' | 'resolved'
  created_at: string
  last_message_at: string
}

export function listManagers(): Promise<Manager[]> {
  return get('/managers')
}

// listInquiries returns the inquiries of the manager's tenants: those that need
// the manager first, then by latest message.
export function listInquiries(managerID: string): Promise<Inquiry[]> {
  return get('/inquiries', { 'X-Manager-ID': managerID })
}

async function get<T>(path: string, headers?: Record<string, string>): Promise<T> {
  const response = await fetch(baseURL + path, { headers })
  if (!response.ok) {
    throw new Error(`GET ${path}: ${response.status}`)
  }
  return response.json()
}
