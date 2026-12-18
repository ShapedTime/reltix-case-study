import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'

import { listManagers, type Manager } from './api'
import { saveManager } from './selected-manager'

function SelectManager() {
  const [managers, setManagers] = useState<Manager[]>()
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    listManagers()
      .then(setManagers)
      .catch(() => setFailed(true))
  }, [])

  function openInbox(manager: Manager) {
    saveManager(manager)
    location.assign('/inbox.html')
  }

  return (
    <main className="mx-auto max-w-sm px-4 py-16">
      <h1 className="mb-6 text-2xl font-semibold">Select manager</h1>

      {failed && <p className="text-red-700">Could not load the managers.</p>}
      {!failed && !managers && <p className="text-gray-500">Loading…</p>}
      {managers?.length === 0 && <p className="text-gray-500">There are no managers.</p>}

      <ul className="space-y-3">
        {managers?.map((manager) => (
          <li key={manager.id}>
            <button
              className="w-full cursor-pointer rounded-lg border border-gray-200 bg-white px-4 py-3 text-left hover:border-gray-400"
              onClick={() => openInbox(manager)}
            >
              {manager.name}
            </button>
          </li>
        ))}
      </ul>
    </main>
  )
}

createRoot(document.getElementById('root')!).render(<SelectManager />)
