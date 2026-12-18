import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'

import { listInquiries, type Inquiry, type Manager } from './api'
import { categoryLabels, formatTime, statusLabels } from './inquiry-format'
import { loadManager } from './selected-manager'

function Inbox({ manager }: { manager: Manager }) {
  const [inquiries, setInquiries] = useState<Inquiry[]>()
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    listInquiries(manager.id)
      .then(setInquiries)
      .catch(() => setFailed(true))
  }, [manager.id])

  return (
    <main className="mx-auto max-w-5xl px-4 py-10">
      <header className="mb-6 flex items-baseline justify-between">
        <h1 className="text-2xl font-semibold">Inbox of {manager.name}</h1>
        <a className="text-blue-700 hover:underline" href="/">
          Switch manager
        </a>
      </header>

      {failed && <p className="text-red-700">Could not load the inquiries.</p>}
      {!failed && !inquiries && <p className="text-gray-500">Loading…</p>}
      {inquiries?.length === 0 && <p className="text-gray-500">There are no inquiries.</p>}
      {inquiries && inquiries.length > 0 && <InquiryTable inquiries={inquiries} />}
    </main>
  )
}

function InquiryTable({ inquiries }: { inquiries: Inquiry[] }) {
  return (
    <div className="overflow-x-auto rounded-lg border border-gray-200 bg-white">
      <table className="w-full text-left whitespace-nowrap">
        <thead className="border-b border-gray-200 text-sm text-gray-500">
          <tr>
            <th className="px-4 py-3 font-medium">Tenant</th>
            <th className="px-4 py-3 font-medium">Reference</th>
            <th className="px-4 py-3 font-medium">Category</th>
            <th className="px-4 py-3 font-medium">Status</th>
            <th className="px-4 py-3 font-medium">Last message</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-gray-200">
          {inquiries.map((inquiry) => (
            <tr key={inquiry.id} className={inquiry.status === 'needs_manager' ? 'bg-amber-50 font-medium' : ''}>
              <td className="px-4 py-3">
                <a className="text-blue-700 hover:underline" href={`/inquiry.html?id=${inquiry.id}`}>
                  {inquiry.tenant_name}
                </a>
              </td>
              <td className="px-4 py-3">{inquiry.reference}</td>
              <td className="px-4 py-3">{categoryLabels[inquiry.category]}</td>
              <td className="px-4 py-3">{statusLabels[inquiry.status]}</td>
              <td className="px-4 py-3">{formatTime(inquiry.last_message_at)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

const manager = loadManager()
if (manager) {
  createRoot(document.getElementById('root')!).render(<Inbox manager={manager} />)
} else {
  location.replace('/')
}
