import { useEffect, useRef, useState, type FormEvent } from 'react'
import { createRoot } from 'react-dom/client'

import { getInquiry, NotFoundError, sendReply, type InquiryDetail, type Manager, type Message } from './api'
import { categoryLabels, formatTime, statusLabels } from './inquiry-format'
import { loadManager } from './selected-manager'

const pollInterval = 5000 // milliseconds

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
  const [repliesSent, setRepliesSent] = useState(0)

  // Loads the inquiry now and then every pollInterval. A sent reply starts this
  // over, so that the reply and the new status show right away.
  useEffect(() => {
    let stopped = false
    let timer: number | undefined

    async function poll() {
      try {
        const latest = await getInquiry(manager.id, inquiryID)
        if (stopped) return
        setInquiry(latest)
        setError('')
      } catch (err) {
        if (stopped) return
        if (err instanceof NotFoundError) {
          setInquiry(undefined)
          setError('Inquiry not found.')
          return
        }
        setError('Could not load the inquiry. Trying again…')
      }
      timer = setTimeout(poll, pollInterval)
    }

    poll()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [manager.id, inquiryID, repliesSent])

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
          </header>
          <MessageList messages={inquiry.messages} />
          <ReplyForm
            managerID={manager.id}
            inquiryID={inquiryID}
            onSent={() => setRepliesSent((count) => count + 1)}
          />
        </>
      )}
    </main>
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

function ReplyForm({ managerID, inquiryID, onSent }: { managerID: string; inquiryID: string; onSent: () => void }) {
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
