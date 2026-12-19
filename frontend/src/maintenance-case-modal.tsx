import { useEffect, useRef, useState, type FormEvent } from 'react'

import { updateMaintenanceCase, type MaintenanceCase } from './api'
import { caseStatusLabels } from './inquiry-format'

const fieldClass = 'rounded-lg border border-gray-200 bg-white px-3 py-2'

// MaintenanceCaseModal shows a case and lets the manager change its status. It is
// open as long as it is rendered.
export function MaintenanceCaseModal({
  managerID,
  maintenanceCase,
  onSaved,
  onClose,
}: {
  managerID: string
  maintenanceCase: MaintenanceCase
  onSaved: () => void
  onClose: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [status, setStatus] = useState(maintenanceCase.status)
  const [date, setDate] = useState(maintenanceCase.scheduled_for ?? '')
  const [warned, setWarned] = useState(false) // that the date is in the past
  const [saving, setSaving] = useState(false)
  const [failed, setFailed] = useState(false)
  const [tenantNotTold, setTenantNotTold] = useState(false)

  useEffect(() => dialog.current?.showModal(), [])

  const scheduling = status === 'scheduled'
  const unchanged =
    status === maintenanceCase.status && (!scheduling || date === (maintenanceCase.scheduled_for ?? ''))

  async function save(event: FormEvent) {
    event.preventDefault()
    if (status === 'open') return // a case can't be set to open
    // UTC, as in the API, which doesn't tell the tenant about a past date.
    const today = new Date().toISOString().slice(0, 10)
    if (scheduling && date < today && !warned) {
      setWarned(true)
      return
    }

    setSaving(true)
    setFailed(false)
    try {
      const saved = await updateMaintenanceCase(managerID, maintenanceCase.id, status, scheduling ? date : null)
      onSaved()
      if (saved.notification_failed) {
        setTenantNotTold(true)
      } else {
        dialog.current?.close()
      }
    } catch {
      setFailed(true)
    } finally {
      setSaving(false)
    }
  }

  return (
    <dialog
      ref={dialog}
      className="m-auto w-full max-w-md rounded-lg p-6 text-gray-900 backdrop:bg-black/40"
      aria-labelledby="maintenance-case-title"
      // Escape must not close it while saving: the manager would not see a failure.
      onCancel={(event) => saving && event.preventDefault()}
      onClose={onClose}
    >
      <h2 id="maintenance-case-title" className="text-xl font-semibold">
        Maintenance case
      </h2>
      <p className="text-gray-500">{maintenanceCase.tenant_name}</p>
      <p className="my-4 wrap-anywhere whitespace-pre-wrap">{maintenanceCase.description}</p>

      <form className="flex flex-col gap-4" onSubmit={save}>
        {tenantNotTold ? (
          <p className="text-amber-800">
            The case is saved, but the message to the tenant could not be sent. Please write to them yourself.
          </p>
        ) : (
          <>
            <label className="flex flex-col gap-1">
              Status
              <select
                className={fieldClass}
                disabled={saving}
                value={status}
                onChange={(event) => {
                  setStatus(event.target.value as MaintenanceCase['status'])
                  setWarned(false)
                }}
              >
                {maintenanceCase.status === 'open' && <option value="open">{caseStatusLabels.open}</option>}
                <option value="scheduled">{caseStatusLabels.scheduled}</option>
                <option value="cancelled">{caseStatusLabels.cancelled}</option>
                <option value="done">{caseStatusLabels.done}</option>
              </select>
            </label>
            {scheduling && (
              <label className="flex flex-col gap-1">
                Date of the visit
                <input
                  className={fieldClass}
                  type="date"
                  max="9999-12-31" // stops years with more than four digits
                  required
                  disabled={saving}
                  value={date}
                  onChange={(event) => {
                    setDate(event.target.value)
                    setWarned(false)
                  }}
                />
              </label>
            )}
            {warned && <p className="text-amber-800">This date is in the past. The tenant won't get a message.</p>}
            {failed && <p className="text-red-700">Could not save the case. Please try again.</p>}
          </>
        )}

        <div className="flex justify-end gap-2">
          <button
            type="button"
            className="cursor-pointer rounded-lg px-4 py-2 hover:bg-gray-100 disabled:cursor-default disabled:opacity-50"
            disabled={saving}
            onClick={() => dialog.current?.close()}
          >
            Close
          </button>
          {!tenantNotTold && (
            <button
              className="cursor-pointer rounded-lg bg-blue-700 px-4 py-2 text-white hover:bg-blue-800 disabled:cursor-default disabled:opacity-50"
              disabled={saving || unchanged}
            >
              {saving ? 'Saving…' : warned ? 'Save anyway' : 'Save'}
            </button>
          )}
        </div>
      </form>
    </dialog>
  )
}
