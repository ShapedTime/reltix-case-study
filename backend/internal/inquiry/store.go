package inquiry

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
)

// store runs the package's SQL in one scoped transaction. Service.withScope
// hands one to its callback.
type store struct{ tx pgx.Tx }

// insertInquiry adds an inquiry without messages. An empty category is stored
// as NULL.
func (db store) insertInquiry(ctx context.Context, tenantID uuid.UUID, category Category) (Inquiry, error) {
	rows, _ := db.tx.Query(ctx, `
		INSERT INTO inquiry.inquiries (tenant_id, category)
		VALUES ($1, NULLIF($2, ''))
		RETURNING id, reference, tenant_id, COALESCE(category, '') AS category,
		          status, handled_by, COALESCE(escalation_reason, '') AS escalation_reason,
		          created_at, last_message_at`,
		tenantID, category)
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Inquiry])
}

// insertMessage adds a message to an inquiry. It doesn't update the inquiry's
// last_message_at; touchInquiry does.
func (db store) insertMessage(ctx context.Context, inquiryID, tenantID uuid.UUID, direction string, author Author, body string) (Message, error) {
	rows, _ := db.tx.Query(ctx, `
		INSERT INTO inquiry.inquiry_messages (inquiry_id, tenant_id, direction, author, body)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, author, body, created_at`,
		inquiryID, tenantID, direction, author, body)
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Message])
}

// touchInquiry updates the inquiry for a new message by the author and returns
// its tenant. It sets last_message_at to now. A manager's message makes the manager
// handle the inquiry and sets waiting_on_tenant. From then on, the tenant's set
// needs_manager. It returns errs.ErrInquiryNotFound if the inquiry is not within the
// scope.
//
// now() is when the transaction started. A later last_message_at means that
// another message was saved since, while this one was being sent. It is kept, and
// the manager must not miss it: if the bot handled the inquiry until now, the
// status becomes needs_manager. Otherwise, the other message has already set it.
func (db store) touchInquiry(ctx context.Context, scope Scope, inquiryID uuid.UUID, author Author) (uuid.UUID, error) {
	var tenantID uuid.UUID
	var err error
	if scope.isManager() {
		err = db.tx.QueryRow(ctx, `
			UPDATE inquiry.inquiries
			SET status = CASE WHEN last_message_at <= now() THEN 'waiting_on_tenant'
			                  WHEN handled_by = 'bot' THEN 'needs_manager'
			                  ELSE status END,
			    handled_by = 'manager',
			    last_message_at = GREATEST(last_message_at, now()), updated_at = now()
			WHERE id = $1
			  AND tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $2)
			RETURNING tenant_id`,
			inquiryID, scope.managerID).Scan(&tenantID)
	} else {
		err = db.tx.QueryRow(ctx, `
			UPDATE inquiry.inquiries
			SET status = CASE WHEN handled_by = 'manager' AND $3 = 'tenant' THEN 'needs_manager' ELSE status END,
			    last_message_at = GREATEST(last_message_at, now()), updated_at = now()
			WHERE id = $1
			  AND tenant_id = $2
			RETURNING tenant_id`,
			inquiryID, scope.tenantID, author).Scan(&tenantID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil(), errs.ErrInquiryNotFound
	}
	return tenantID, err
}

// selectInquiry returns an inquiry with its messages. It returns
// errs.ErrInquiryNotFound if the inquiry is not within the scope.
func (db store) selectInquiry(ctx context.Context, scope Scope, inquiryID uuid.UUID) (Inquiry, error) {
	var rows pgx.Rows
	if scope.isManager() {
		rows, _ = db.tx.Query(ctx, `
			SELECT i.id, i.reference, i.tenant_id, COALESCE(i.category, '') AS category,
			       i.status, i.handled_by, COALESCE(i.escalation_reason, '') AS escalation_reason,
			       i.created_at, i.last_message_at,
			       m.id         AS message_id,
			       m.author     AS message_author,
			       m.body       AS message_body,
			       m.created_at AS message_created_at
			FROM inquiry.inquiries i
			JOIN inquiry.inquiry_messages m ON m.tenant_id = i.tenant_id AND m.inquiry_id = i.id
			WHERE i.id = $1
			  AND i.tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $2)
			ORDER BY m.created_at`,
			inquiryID, scope.managerID)
	} else {
		rows, _ = db.tx.Query(ctx, `
			SELECT i.id, i.reference, i.tenant_id, COALESCE(i.category, '') AS category,
			       i.status, i.handled_by, COALESCE(i.escalation_reason, '') AS escalation_reason,
			       i.created_at, i.last_message_at,
			       m.id         AS message_id,
			       m.author     AS message_author,
			       m.body       AS message_body,
			       m.created_at AS message_created_at
			FROM inquiry.inquiries i
			JOIN inquiry.inquiry_messages m ON m.tenant_id = i.tenant_id AND m.inquiry_id = i.id
			WHERE i.id = $1
			  AND i.tenant_id = $2
			ORDER BY m.created_at`,
			inquiryID, scope.tenantID)
	}
	inqs, err := collectWithMessages(rows)
	if err != nil {
		return Inquiry{}, err
	}
	if len(inqs) == 0 {
		return Inquiry{}, errs.ErrInquiryNotFound
	}
	return inqs[0], nil
}

// selectInquiriesByManager returns the inquiries of the manager's tenants,
// without messages: those that need the manager first, emergencies before others,
// and resolved ones last. Within these, they are sorted by latest message.
func (db store) selectInquiriesByManager(ctx context.Context, managerID uuid.UUID) ([]Inquiry, error) {
	rows, _ := db.tx.Query(ctx, `
		SELECT id, reference, tenant_id, COALESCE(category, '') AS category,
		       status, handled_by, COALESCE(escalation_reason, '') AS escalation_reason,
		       created_at, last_message_at
		FROM inquiry.inquiries
		WHERE tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $1)
		ORDER BY (status = 'needs_manager') DESC,
		         -- An emergency that the manager has answered is sorted like the rest.
		         (status = 'needs_manager' AND escalation_reason IS NOT DISTINCT FROM 'emergency') DESC,
		         (status = 'resolved'),
		         last_message_at DESC`,
		managerID)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Inquiry])
}

// selectInquiriesByTenant returns the tenant's inquiries with their messages,
// by latest message, newest first. limit caps the number of inquiries; 0
// returns all.
func (db store) selectInquiriesByTenant(ctx context.Context, tenantID uuid.UUID, limit int) ([]Inquiry, error) {
	rows, _ := db.tx.Query(ctx, `
		SELECT i.id, i.reference, i.tenant_id, COALESCE(i.category, '') AS category,
		       i.status, i.handled_by, COALESCE(i.escalation_reason, '') AS escalation_reason,
		       i.created_at, i.last_message_at,
		       m.id         AS message_id,
		       m.author     AS message_author,
		       m.body       AS message_body,
		       m.created_at AS message_created_at
		-- Limit the inquiries before joining, so the limit counts inquiries, not messages.
		FROM (
		  SELECT *
		  FROM inquiry.inquiries
		  WHERE tenant_id = $1
		  ORDER BY last_message_at DESC
		  LIMIT NULLIF($2, 0) -- LIMIT NULL means no limit
		) i
		JOIN inquiry.inquiry_messages m ON m.tenant_id = i.tenant_id AND m.inquiry_id = i.id
		ORDER BY i.last_message_at DESC, i.id, m.created_at`,
		tenantID, limit)
	return collectWithMessages(rows)
}

// escalateInquiry sets the inquiry's status to needs_manager and its reason, but
// an emergency stays one. The manager then handles it, unless the bot only failed
// to answer: it can answer the next message. It returns errs.ErrInquiryNotFound if
// the inquiry is not the tenant's.
func (db store) escalateInquiry(ctx context.Context, tenantID, inquiryID uuid.UUID, reason EscalationReason) error {
	tag, err := db.tx.Exec(ctx, `
		UPDATE inquiry.inquiries
		SET status = 'needs_manager',
		    escalation_reason = CASE WHEN escalation_reason = 'emergency' THEN 'emergency' ELSE $3 END,
		    handled_by = CASE WHEN $3 IN ('llm_unavailable', 'reply_unavailable') THEN handled_by ELSE 'manager' END,
		    updated_at = now()
		WHERE id = $1
		  AND tenant_id = $2`,
		inquiryID, tenantID, reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errs.ErrInquiryNotFound
	}
	return nil
}

// resolveByManager resolves an inquiry of the manager's tenants, whatever its
// status, and hands it back to the bot unless it was an emergency. It returns
// errs.ErrInquiryChanged if the latest message is not from lastMessageAt, and
// errs.ErrInquiryNotFound if the inquiry is not the manager's.
func (db store) resolveByManager(ctx context.Context, managerID, inquiryID uuid.UUID, lastMessageAt time.Time) error {
	tag, err := db.tx.Exec(ctx, `
		UPDATE inquiry.inquiries
		SET status = 'resolved', resolved_at = now(),
		    handled_by = CASE WHEN escalation_reason = 'emergency' THEN 'manager' ELSE 'bot' END,
		    updated_at = now()
		WHERE id = $1
		  AND tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $2)
		  AND last_message_at = $3`,
		inquiryID, managerID, lastMessageAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err := db.selectInquiry(ctx, AsManager(managerID), inquiryID); err != nil {
			return err
		}
		return errs.ErrInquiryChanged
	}
	return nil
}

// resolveByBot resolves the tenant's inquiry. It returns
// errs.ErrInquiryNeedsManager if the bot isn't the only one handling it, and
// errs.ErrInquiryNotFound if the inquiry is not the tenant's.
func (db store) resolveByBot(ctx context.Context, tenantID, inquiryID uuid.UUID) error {
	tag, err := db.tx.Exec(ctx, `
		UPDATE inquiry.inquiries
		SET status = 'resolved', resolved_at = now(), updated_at = now()
		WHERE id = $1
		  AND tenant_id = $2
		  AND status = 'bot_handling'`,
		inquiryID, tenantID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err := db.selectInquiry(ctx, AsTenant(tenantID), inquiryID); err != nil {
			return err
		}
		return errs.ErrInquiryNeedsManager
	}
	return nil
}

// resolveByClosedCase resolves the inquiry that the tenant's closed case belongs
// to, and hands it back to the bot unless it was an emergency. It does nothing if
// the tenant still waits for the manager's answer.
func (db store) resolveByClosedCase(ctx context.Context, tenantID, caseID uuid.UUID) error {
	_, err := db.tx.Exec(ctx, `
		UPDATE inquiry.inquiries
		SET status = 'resolved', resolved_at = now(),
		    handled_by = CASE WHEN escalation_reason = 'emergency' THEN 'manager' ELSE 'bot' END,
		    updated_at = now()
		WHERE maintenance_case_id = $1
		  AND tenant_id = $2
		  AND status IN ('bot_handling', 'waiting_on_tenant')`,
		caseID, tenantID)
	return err
}

// updateCategory sets the inquiry's category. It returns errs.ErrInquiryNotFound
// if the inquiry is not the tenant's.
func (db store) updateCategory(ctx context.Context, tenantID, inquiryID uuid.UUID, category Category) error {
	tag, err := db.tx.Exec(ctx, `
		UPDATE inquiry.inquiries
		SET category = $3, updated_at = now()
		WHERE id = $1
		  AND tenant_id = $2`,
		inquiryID, tenantID, category)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errs.ErrInquiryNotFound
	}
	return nil
}

// lockInquiry locks the inquiry until the transaction ends and reports whether
// it has a maintenance case. It returns errs.ErrInquiryNotFound if the inquiry
// is not the tenant's.
func (db store) lockInquiry(ctx context.Context, tenantID, inquiryID uuid.UUID) (hasCase bool, err error) {
	err = db.tx.QueryRow(ctx, `
		SELECT maintenance_case_id IS NOT NULL
		FROM inquiry.inquiries
		WHERE id = $1
		  AND tenant_id = $2
		FOR UPDATE`,
		inquiryID, tenantID).Scan(&hasCase)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, errs.ErrInquiryNotFound
	}
	return hasCase, err
}

func (db store) linkMaintenanceCase(ctx context.Context, tenantID, inquiryID, caseID uuid.UUID) error {
	_, err := db.tx.Exec(ctx, `
		UPDATE inquiry.inquiries
		SET maintenance_case_id = $3, updated_at = now()
		WHERE id = $1
		  AND tenant_id = $2`,
		inquiryID, tenantID, caseID)
	return err
}

// selectMaintenanceCaseID returns the id of the inquiry's case in the platform.
// It returns errs.ErrMaintenanceCaseNotFound if the inquiry has none or is not
// the tenant's.
func (db store) selectMaintenanceCaseID(ctx context.Context, tenantID, inquiryID uuid.UUID) (uuid.UUID, error) {
	var caseID uuid.UUID
	err := db.tx.QueryRow(ctx, `
		SELECT maintenance_case_id
		FROM inquiry.inquiries
		WHERE id = $1
		  AND tenant_id = $2
		  AND maintenance_case_id IS NOT NULL`,
		inquiryID, tenantID).Scan(&caseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil(), errs.ErrMaintenanceCaseNotFound
	}
	return caseID, err
}

// selectInquiryByCase returns the id and the reference of the inquiry that the
// case belongs to. It returns errs.ErrInquiryNotFound if the tenant has none.
func (db store) selectInquiryByCase(ctx context.Context, tenantID, caseID uuid.UUID) (inquiryID uuid.UUID, reference string, err error) {
	err = db.tx.QueryRow(ctx, `
		SELECT id, reference
		FROM inquiry.inquiries
		WHERE maintenance_case_id = $1
		  AND tenant_id = $2`,
		caseID, tenantID).Scan(&inquiryID, &reference)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil(), "", errs.ErrInquiryNotFound
	}
	return inquiryID, reference, err
}

// collectWithMessages reads rows of inquiries joined with their messages, one
// row per message, into inquiries that each hold their messages. The query
// selects the inquiry columns and the message columns as message_id,
// message_author, message_body and message_created_at, and returns the rows of
// one inquiry next to each other.
func collectWithMessages(rows pgx.Rows) ([]Inquiry, error) {
	type row struct {
		Inquiry
		MessageID        uuid.UUID `db:"message_id"`
		MessageAuthor    Author    `db:"message_author"`
		MessageBody      string    `db:"message_body"`
		MessageCreatedAt time.Time `db:"message_created_at"`
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[row])
	if err != nil {
		return nil, err
	}

	var inqs []Inquiry
	for _, r := range found {
		if len(inqs) == 0 || inqs[len(inqs)-1].ID != r.ID {
			inqs = append(inqs, r.Inquiry)
		}
		last := &inqs[len(inqs)-1]
		last.Messages = append(last.Messages, Message{
			ID:        r.MessageID,
			Author:    r.MessageAuthor,
			Body:      r.MessageBody,
			CreatedAt: r.MessageCreatedAt,
		})
	}
	return inqs, nil
}
