package inquiry

import (
	"time"
	"uuid"
)

type Category string

const (
	CategoryRepair      Category = "repair"
	CategoryStatus      Category = "status"
	CategoryGeneralInfo Category = "general_info"
)

type Status string

const (
	StatusBotHandling     Status = "bot_handling"
	StatusNeedsManager    Status = "needs_manager"
	StatusWaitingOnTenant Status = "waiting_on_tenant"
	StatusResolved        Status = "resolved"
)

type Author string

const (
	AuthorTenant  Author = "tenant"
	AuthorBot     Author = "bot"
	AuthorManager Author = "manager"
	AuthorSystem  Author = "system"
)

type Inquiry struct {
	ID            uuid.UUID `db:"id"`
	Reference     string    `db:"reference"` // human-friendly, sent to the tenant
	TenantID      uuid.UUID `db:"tenant_id"`
	Category      Category  `db:"category"` // empty when not categorized
	Status        Status    `db:"status"`
	CreatedAt     time.Time `db:"created_at"`
	LastMessageAt time.Time `db:"last_message_at"`
	Messages      []Message `db:"-"` // oldest first; not loaded by ListByManager
}

type Message struct {
	ID        uuid.UUID `db:"id"`
	Author    Author    `db:"author"`
	Body      string    `db:"body"`
	CreatedAt time.Time `db:"created_at"`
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
