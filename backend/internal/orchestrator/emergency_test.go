package orchestrator

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestIsEmergency(t *testing.T) {
	for text, want := range map[string]bool{
		"I smell gas":                            true,
		"GAS LEAK!!!":                            true,
		"there's a strong smell of\ngas here":    true,
		"The kitchen is on fire, please help":    true,
		"help,burst pipe":                        true,
		"I'm locked out":                         true,
		"kitchen tap is leaking":                 false,
		"What does the button fire alarm do?":    false, // contains "on fire", but not as words
		"The smoke detector beeps":               false,
		"Who do I tell about my new gas supply?": false,
		"":                                       false,
	} {
		if got := isEmergency(text); got != want {
			t.Errorf("isEmergency(%q) = %v, want %v", text, got, want)
		}
	}
}

// Keywords are compared with lowercase words that are separated by single spaces,
// so one that is written differently would never match.
func TestEmergencyKeywordsMatch(t *testing.T) {
	for _, keyword := range emergencyKeywords {
		if !isEmergency(keyword) {
			t.Errorf("a message that is just %q is no emergency", keyword)
		}
	}
}

func TestEmergencyKeywordNeedsNoAgent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inquiries := &flowInquiries{}

		// Calling the nil agent would panic.
		New(nil, inquiries).IngestInboundMessage(testInquiry.TenantID, "I smell gas")
		synctest.Wait()

		want := []string{`create "emergency": I smell gas`, "send by system: " + emergencyReply}
		if got := inquiries.recorded(); !slices.Equal(got, want) {
			t.Errorf("events = %q, want %q", got, want)
		}
	})
}

func TestEmergencyKeywordSkipsQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inquiries := &flowInquiries{}
		svc := New(slowAgent{}, inquiries)

		svc.IngestInboundMessage(testInquiry.TenantID, "Hi")
		svc.IngestInboundMessage(testInquiry.TenantID, "I smell gas")
		synctest.Wait() // no time passes: the agent still works on the first message

		if got, want := inquiries.recorded(), "send by system: "+emergencyReply; !slices.Contains(got, want) {
			t.Errorf("events = %q, want them to contain %q", got, want)
		}

		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if got, want := inquiries.recorded(), "send by bot: re Hi"; !slices.Contains(got, want) {
			t.Errorf("events = %q, want them to contain %q", got, want)
		}
	})
}
