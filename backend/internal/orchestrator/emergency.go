package orchestrator

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
)

// emergencyReply is what the tenant gets in an emergency. It is fixed, so that it
// doesn't depend on the LLM.
const emergencyReply = "This sounds like an emergency. If you smell gas or see fire, leave the building first. " +
	"If anyone is in danger, call 112. Your property manager has been alerted and will reply here."

// emergencyKeywords are lowercase words that all but guarantee an emergency. A
// false alarm is better than a missed one, but the categorizer catches what isn't
// listed here, so keep them specific.
var emergencyKeywords = []string{
	"gas leak",
	"gas smell",
	"smell gas",
	"smell of gas",
	"smells of gas",
	"smells like gas",
	"carbon monoxide",
	"on fire",
	"there is a fire",
	"burst pipe",
	"pipe burst",
	"flooding",
	"locked out",
}

// isEmergency reports whether the message contains one of the emergencyKeywords
// as whole words, whatever the case, punctuation and line breaks.
func isEmergency(text string) bool {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
	// The spaces around it let a keyword match at the start and the end too.
	normalized := " " + strings.Join(words, " ") + " "
	return slices.ContainsFunc(emergencyKeywords, func(keyword string) bool {
		return strings.Contains(normalized, " "+keyword+" ")
	})
}

// handleEmergency opens an inquiry that is with the manager from the start and
// tells the tenant how to stay safe. It always opens a new one: finding out
// whether the message belongs to an earlier inquiry would take the LLM.
func (s *Service) handleEmergency(ctx context.Context, tenantID uuid.UUID, text string) error {
	inq, err := s.inquiries.Create(ctx, tenantID, inquiry.CategoryEmergency, text)
	if err != nil {
		return err
	}
	if _, err := s.inquiries.SendMessageToTenant(ctx, inquiry.AsTenant(tenantID), inq.ID, inquiry.AuthorSystem, emergencyReply); err != nil {
		return fmt.Errorf("inquiry %s: send emergency reply: %w", inq.Reference, err)
	}
	return nil
}
