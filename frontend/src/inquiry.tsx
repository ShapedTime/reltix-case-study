import { useEffect, useRef, useState, type FormEvent } from 'react'
import { createRoot } from 'react-dom/client'

import {
  ConflictError,
  getInquiry,
  NotFoundError,
  resolveInquiry,
  sendReply,
  type InquiryDetail,
  type MaintenanceCase,
  type Manager,
  type Message,
} from './api'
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

// Telegram rejects longer messages.
const maxReplyLength = 4096

const authorLabels: Record<Message['author'], string> = {
  tenant: 'Tenant',
  bot: 'Bot',
  manager: 'Manager',
  system: 'System',
}

function InquiryPage({ manager, inquiryID }: { manager: Manager; inquiryID: string }) {
  const [inquiry, setInquiry] = useState<InquiryDetail>()
  const [error, setError] = useState('')
  const [changes, setChanges] = useState(0) // what was sent, saved and resolved here
  // The case as it was when the manager opened it, so that loading the inquiry
  // again doesn't change the form while they use it.
  const [openCase, setOpenCase] = useState<MaintenanceCase>()

  // Keeps the inquiry up to date. A change starts this over, so that the new
  // message and status show right away.
  useEffect(
    () =>
      startPolling(
        () => getInquiry(manager.id, inquiryID),
        (latest) => {
          setInquiry(latest)
          setError('')
        },
        (err) => {
          if (err instanceof NotFoundError) {
            setInquiry(undefined)
            setError('Inquiry not found.')
            return false
          }
          setError('Could not load the inquiry. Trying again…')
          return true
        },
      ),
    [manager.id, inquiryID, changes],
  )

  return (
    <main className="mx-auto flex h-dvh max-w-3xl flex-col gap-4 px-4 py-6">
      <a className="self-start text-blue-700 hover:underline" href="/inbox.html">
        Back to inbox
      </a>

      {error && <p className="text-red-700">{error}</p>}
      {!error && !inquiry && <p className="text-gray-500">Loading…</p>}
      {inquiry && (
        <>
          <header>
            <h1 className="text-2xl font-semibold">{inquiry.tenant_name}</h1>
            <p className="text-gray-500">
              {inquiry.reference} · {categoryLabels[inquiry.category]} · {statusLabels[inquiry.status]}
            </p>
            {inquiry.escalation_reason && (
              <p className={inquiry.escalation_reason === 'emergency' ? 'font-semibold text-red-700' : 'text-gray-500'}>
                Sent to you because: {escalationReasonLabels[inquiry.escalation_reason]}
              </p>
            )}
            {inquiry.maintenance_case && (
              <CaseButton maintenanceCase={inquiry.maintenance_case} onOpen={setOpenCase} />
            )}
            {inquiry.status !== 'resolved' && (
              <ResolveButton
                managerID={manager.id}
                inquiry={inquiry}
                onChanged={() => setChanges((count) => count + 1)}
              />
            )}
          </header>
          <MessageList messages={inquiry.messages} />
          <ReplyForm
            managerID={manager.id}
            inquiryID={inquiryID}
            handledByBot={inquiry.handled_by === 'bot'}
            onSent={() => setChanges((count) => count + 1)}
          />
        </>
      )}
      {openCase && (
        <MaintenanceCaseModal
          managerID={manager.id}
          maintenanceCase={openCase}
          onSaved={() => setChanges((count) => count + 1)}
          onClose={() => setOpenCase(undefined)}
        />
      )}
    </main>
  )
}

function CaseButton({
  maintenanceCase,
  onOpen,
}: {
  maintenanceCase: MaintenanceCase
  onOpen: (maintenanceCase: MaintenanceCase) => void
}) {
  return (
    <button className="cursor-pointer text-blue-700 hover:underline" onClick={() => onOpen(maintenanceCase)}>
      Maintenance case: {caseStatusLabels[maintenanceCase.status]}
      {maintenanceCase.scheduled_for && ` · Visit on ${formatDate(maintenanceCase.scheduled_for)}`}
    </button>
  )
}

// ResolveButton calls onChanged once the inquiry is resolved, and also if it has a
// new message, so that the page shows it.
function ResolveButton({
  managerID,
  inquiry,
  onChanged,
}: {
  managerID: string
  inquiry: InquiryDetail
  onChanged: () => void
}) {
  const [resolving, setResolving] = useState(false)
  const [error, setError] = useState('')

  async function resolve() {
    setResolving(true)
    setError('')
    try {
      await resolveInquiry(managerID, inquiry)
      onChanged()
    } catch (err) {
      if (err instanceof ConflictError) {
        setError('There is a new message. Please read it before you resolve the inquiry.')
        onChanged()
      } else {
        setError('Could not resolve the inquiry. Please try again.')
      }
    } finally {
      setResolving(false)
    }
  }

  return (
    <div className="mt-2 flex items-center gap-3">
      <button
        className="cursor-pointer rounded-lg border border-gray-300 bg-white px-3 py-1 hover:bg-gray-100 disabled:cursor-default disabled:opacity-50"
        disabled={resolving}
        onClick={resolve}
      >
        {resolving ? 'Resolving…' : 'Resolve'}
      </button>
      {error && <p className="text-red-700">{error}</p>}
    </div>
  )
}

function MessageList({ messages }: { messages: Message[] }) {
  const list = useRef<HTMLOListElement>(null)

  // Show the latest message on opening and whenever there is a new one.
  useEffect(() => {
    list.current?.scrollTo({ top: list.current.scrollHeight })
  }, [messages.length])

  return (
    <ol ref={list} className="flex-1 space-y-4 overflow-y-auto rounded-lg border border-gray-200 bg-white p-4">
      {messages.map((message) => {
        const fromTenant = message.author === 'tenant'
        return (
          <li key={message.id} className={`flex flex-col ${fromTenant ? 'items-start' : 'items-end'}`}>
            <p className="mb-1 text-sm text-gray-500">
              {authorLabels[message.author]} · {formatTime(message.created_at)}
            </p>
            <p
              className={`max-w-4/5 rounded-lg px-4 py-2 wrap-anywhere whitespace-pre-wrap ${fromTenant ? 'bg-gray-100' : 'bg-blue-50'}`}
            >
              {message.body}
            </p>
          </li>
        )
      })}
    </ol>
  )
}

function ReplyForm({
  managerID,
  inquiryID,
  handledByBot,
  onSent,
}: {
  managerID: string
  inquiryID: string
  handledByBot: boolean
  onSent: () => void
}) {
  const [text, setText] = useState('')
  const [sending, setSending] = useState(false)
  const [failed, setFailed] = useState(false)

  async function send(event: FormEvent) {
    event.preventDefault()
    setSending(true)
    setFailed(false)
    try {
      await sendReply(managerID, inquiryID, text)
      setText('')
      onSent()
    } catch {
      setFailed(true)
    } finally {
      setSending(false)
    }
  }

  return (
    <form className="flex flex-col gap-2" onSubmit={send}>
      <textarea
        className="w-full rounded-lg border border-gray-200 bg-white px-4 py-3"
        aria-label="Reply to the tenant"
        placeholder="Reply to the tenant"
        rows={3}
        maxLength={maxReplyLength}
        readOnly={sending}
        value={text}
        onChange={(event) => setText(event.target.value)}
      />
      {text.length >= maxReplyLength && (
        <p className="text-sm text-gray-500">A reply can have at most {maxReplyLength} characters.</p>
      )}
      {handledByBot && (
        <p className="text-sm text-gray-500">
          If you reply, you take over from the bot until the inquiry is resolved.
        </p>
      )}
      {failed && <p className="text-red-700">Could not send the message. Please try again.</p>}
      <button
        className="cursor-pointer self-end rounded-lg bg-blue-700 px-4 py-2 text-white hover:bg-blue-800 disabled:cursor-default disabled:opacity-50"
        disabled={sending || text.trim() === ''}
      >
        {sending ? 'Sending…' : 'Send'}
      </button>
    </form>
  )
}

const manager = loadManager()
const inquiryID = new URLSearchParams(location.search).get('id')
if (!manager) {
  location.replace('/')
} else if (!inquiryID) {
  location.replace('/inbox.html')
} else {
  createRoot(document.getElementById('root')!).render(<InquiryPage manager={manager} inquiryID={inquiryID} />)
}
