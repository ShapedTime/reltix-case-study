package inquiry

import (
	"time"
	"uuid"
)

type Category string

const (
	CategoryRepair      Category = "repair"
	CategoryGeneralInfo Category = "general_info"
	CategoryEmergency   Category = "emergency" // only for new inquiries, which are then escalated from the start
)

type Status string

const (
	StatusBotHandling     Status = "bot_handling"
	StatusNeedsManager    Status = "needs_manager"
	StatusWaitingOnTenant Status = "waiting_on_tenant"
	StatusResolved        Status = "resolved"
)

// EscalationReason is why an inquiry needs a manager.
type EscalationReason string

const (
	ReasonBotAsked         EscalationReason = "bot_asked"
	ReasonTenantAsked      EscalationReason = "tenant_asked"
	ReasonEmergency        EscalationReason = "emergency"
	ReasonLLMUnavailable   EscalationReason = "llm_unavailable"
	ReasonReplyUnavailable EscalationReason = "reply_unavailable" // the bot's reply could not be sent
)

type Author string

const (
	AuthorTenant  Author = "tenant"
	AuthorBot     Author = "bot"
	AuthorManager Author = "manager"
	AuthorSystem  Author = "system"
)

type Inquiry struct {
	ID               uuid.UUID        `db:"id"`
	Reference        string           `db:"reference"` // human-friendly, sent to the tenant
	TenantID         uuid.UUID        `db:"tenant_id"`
	Category         Category         `db:"category"` // empty when no category fits or the LLM failed
	Status           Status           `db:"status"`
	EscalationReason EscalationReason `db:"escalation_reason"` // empty if never escalated
	CreatedAt        time.Time        `db:"created_at"`
	LastMessageAt    time.Time        `db:"last_message_at"`
	Messages         []Message        `db:"-"` // oldest first; not loaded by ListByManager
}

// Escalated reports whether the inquiry was ever handed to the manager, who then
// answers instead of the bot.
func (i Inquiry) Escalated() bool {
	return i.EscalationReason != ""
}

type Message struct {
	ID        uuid.UUID `db:"id"`
	Author    Author    `db:"author"`
	Body      string    `db:"body"`
	CreatedAt time.Time `db:"created_at"`
}

type CaseStatus string

const (
	CaseOpen      CaseStatus = "open" // no visit scheduled yet
	CaseScheduled CaseStatus = "scheduled"
	CaseCancelled CaseStatus = "cancelled"
	CaseDone      CaseStatus = "done"
)

// MaintenanceCase is a repair case in the existing platform. An inquiry has at
// most one.
type MaintenanceCase struct {
	ID           uuid.UUID  `db:"id"`
	TenantID     uuid.UUID  `db:"tenant_id"`
	Description  string     `db:"description"`
	Status       CaseStatus `db:"status"`
	ScheduledFor *time.Time `db:"scheduled_for"` // a date; nil until a visit is scheduled, kept when the case is closed
}

// Manager is a property manager in the existing platform.
type Manager struct {
	ID   uuid.UUID `db:"id"`
	Name string    `db:"name"`
}

// Tenant is a tenant in the existing platform.
type Tenant struct {
	ID   uuid.UUID `db:"id"`
	Name string    `db:"name"`
}
