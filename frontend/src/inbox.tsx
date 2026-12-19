import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'

import { listInquiries, listMaintenanceCases, type Inquiry, type MaintenanceCase, type Manager } from './api'
import {
  caseStatusLabels,
  categoryLabels,
  escalationReasonLabels,
  formatDate,
  formatTime,
  statusLabels,
} from './inquiry-format'
import { MaintenanceCaseModal } from './maintenance-case-modal'
import { startPolling } from './poll'
import { loadManager } from './selected-manager'

function Inbox({ manager }: { manager: Manager }) {
  const [inquiries, setInquiries] = useState<Inquiry[]>()
  const [cases, setCases] = useState<MaintenanceCase[]>()
  const [openCase, setOpenCase] = useState<MaintenanceCase>()
  const [casesSaved, setCasesSaved] = useState(0)
  const [failed, setFailed] = useState(false)

  // Keeps the inbox up to date, so that new emergencies show up by themselves.
  // Saving a case starts this over, to load everything right away: the message to
  // the tenant also changes the inquiry's latest message.
  useEffect(
    () =>
      startPolling(
        () => Promise.all([listInquiries(manager.id), listMaintenanceCases(manager.id)]),
        ([latestInquiries, latestCases]) => {
          setInquiries(latestInquiries)
          setCases(latestCases)
          setFailed(false)
        },
        () => {
          setFailed(true)
          return true
        },
      ),
    [manager.id, casesSaved],
  )

  return (
    <main className="mx-auto max-w-6xl px-4 py-10">
      <header className="mb-6 flex items-baseline justify-between">
        <h1 className="text-2xl font-semibold">Inbox of {manager.name}</h1>
        <a className="text-blue-700 hover:underline" href="/">
          Switch manager
        </a>
      </header>

      {failed && <p className="mb-4 text-red-700">Could not load the inbox. Trying again…</p>}
      {!failed && !inquiries && <p className="text-gray-500">Loading…</p>}
      {inquiries?.length === 0 && <p className="text-gray-500">There are no inquiries.</p>}
      {inquiries && inquiries.length > 0 && <InquiryTable inquiries={inquiries} />}

      {cases && (
        <section className="mt-10">
          <h2 className="mb-4 text-xl font-semibold">Maintenance cases</h2>
          {cases.length === 0 && <p className="text-gray-500">There are no maintenance cases.</p>}
          {cases.length > 0 && <CaseTable cases={cases} onOpen={setOpenCase} />}
        </section>
      )}
      {openCase && (
        <MaintenanceCaseModal
          managerID={manager.id}
          maintenanceCase={openCase}
          onSaved={() => setCasesSaved((count) => count + 1)}
          onClose={() => setOpenCase(undefined)}
        />
      )}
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
            <th className="px-4 py-3 font-medium">Reason</th>
            <th className="px-4 py-3 font-medium">Last message</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-gray-200">
          {inquiries.map((inquiry) => (
            <tr key={inquiry.id} className={rowClass(inquiry)}>
              <td className="px-4 py-3">
                <a className="text-blue-700 hover:underline" href={`/inquiry.html?id=${inquiry.id}`}>
                  {inquiry.tenant_name}
                </a>
              </td>
              <td className="px-4 py-3">{inquiry.reference}</td>
              <td className="px-4 py-3">{categoryLabels[inquiry.category]}</td>
              <td className="px-4 py-3">{statusLabels[inquiry.status]}</td>
              <td className="px-4 py-3">{escalationReasonLabels[inquiry.escalation_reason]}</td>
              <td className="px-4 py-3">{formatTime(inquiry.last_message_at)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// rowClass highlights the inquiries that need the manager, and emergencies most.
// Resolved ones are greyed out.
function rowClass(inquiry: Inquiry) {
  if (inquiry.status === 'resolved') return 'text-gray-500'
  if (inquiry.status !== 'needs_manager') return ''
  if (inquiry.escalation_reason === 'emergency') return 'bg-red-100 font-semibold text-red-900'
  return 'bg-amber-50 font-medium'
}

function CaseTable({ cases, onOpen }: { cases: MaintenanceCase[]; onOpen: (maintenanceCase: MaintenanceCase) => void }) {
  return (
    <div className="overflow-x-auto rounded-lg border border-gray-200 bg-white">
      <table className="w-full text-left whitespace-nowrap">
        <thead className="border-b border-gray-200 text-sm text-gray-500">
          <tr>
            <th className="px-4 py-3 font-medium">Tenant</th>
            <th className="px-4 py-3 font-medium">Description</th>
            <th className="px-4 py-3 font-medium">Status</th>
            <th className="px-4 py-3 font-medium">Visit</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-gray-200">
          {cases.map((maintenanceCase) => (
            <tr key={maintenanceCase.id}>
              <td className="px-4 py-3">
                <button
                  className="cursor-pointer text-blue-700 hover:underline"
                  onClick={() => onOpen(maintenanceCase)}
                >
                  {maintenanceCase.tenant_name}
                </button>
              </td>
              <td className="min-w-64 px-4 py-3 whitespace-normal">{maintenanceCase.description}</td>
              <td className="px-4 py-3">{caseStatusLabels[maintenanceCase.status]}</td>
              <td className="px-4 py-3">
                {maintenanceCase.scheduled_for ? formatDate(maintenanceCase.scheduled_for) : '–'}
              </td>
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
