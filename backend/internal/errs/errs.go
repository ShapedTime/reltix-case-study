// Package errs holds the sentinel errors that packages share, so they can match
// each other's errors without importing each other.
package errs

import "errors"

// ErrTenantNotFound means no tenant matches the sender's channel identity.
var ErrTenantNotFound = errors.New("tenant not found")

// ErrInquiryNotFound means the inquiry doesn't exist or is outside the caller's
// scope. Callers can't tell which, so it doesn't reveal other tenants' inquiries.
var ErrInquiryNotFound = errors.New("inquiry not found")
