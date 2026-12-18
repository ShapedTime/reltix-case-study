// The picked manager, kept between pages. Stands in for a login session.

import type { Manager } from './api'

const key = 'manager'

export function saveManager(manager: Manager) {
  localStorage.setItem(key, JSON.stringify(manager))
}

export function loadManager(): Manager | null {
  const saved = localStorage.getItem(key)
  return saved ? JSON.parse(saved) : null
}
