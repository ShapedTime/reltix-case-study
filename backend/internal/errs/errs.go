// Package errs holds the sentinel errors that packages share, so they can match
// each other's errors without importing each other.
package errs

import "errors"

// ErrTenantNotFound means no tenant matches the sender's channel identity.
var ErrTenantNotFound = errors.New("tenant not found")

// ErrInquiryNotFound means the inquiry doesn't exist or is outside the caller's
// scope. Callers can't tell which, so it doesn't reveal other tenants' inquiries.
var ErrInquiryNotFound = errors.New("inquiry not found")

// ErrInquiryChanged means the inquiry has a message that the caller hasn't seen.
var ErrInquiryChanged = errors.New("the inquiry has a new message")

// ErrInquiryNeedsManager means only the manager can do this, because they answer
// the inquiry or still have to.
var ErrInquiryNeedsManager = errors.New("the inquiry needs the manager")

// ErrMaintenanceCaseNotFound means the inquiry has no maintenance case, or that
// the inquiry or the case is outside the caller's scope.
var ErrMaintenanceCaseNotFound = errors.New("maintenance case not found")

// ErrMaintenanceCaseExists means the inquiry already has its one maintenance case.
var ErrMaintenanceCaseExists = errors.New("the inquiry already has a maintenance case")
