// Package livetest has what the live tests of the agent and orchestrator packages
// share. Live tests call the Anthropic API with the real prompts, so they cost
// money, take minutes and can fail by chance. They only run on request.
package livetest

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// Timeout is how long one case may take. It is the orchestrator's agentTimeout.
const Timeout = 2 * time.Minute

// The agents' settings. Keep them the same as the defaults in config.yml, so that
// the tests run what the server runs.
var (
	InquirySummary = llm.Settings{Model: "claude-haiku-5-5", MaxTokens: 16000}
	Historic       = llm.Settings{Model: "claude-sonnet-5-5", MaxTokens: 16000}
	Categorizer    = llm.Settings{Model: "claude-haiku-5-5", MaxTokens: 16000}
	Process        = llm.Settings{Model: "claude-sonnet-5-5", MaxTokens: 16000}
)

// LLM returns the real model. It skips the test unless RELTIX_LIVE_TESTS is 1.
func LLM(t *testing.T) *llm.Client {
	t.Helper()
	if os.Getenv("RELTIX_LIVE_TESTS") != "1" {
		t.Skip("calls the Anthropic API: set RELTIX_LIVE_TESTS=1 to run it")
	}
	client, err := llm.New(llm.Config{APIKey: os.Getenv("RELTIX_LLM__API_KEY")})
	if err != nil {
		t.Fatalf("llm.New: %v", err)
	}
	return client
}

// Name returns the name of the i-th case of a table. Every third case is held out:
// prompts are only changed to fix dev cases, so the held-out ones show whether a
// fix works beyond the cases it was made for. Run one set with
// -run 'TestLive.*/dev' or -run 'TestLive.*/heldout'.
func Name(i int, name string) string {
	if i%3 == 2 {
		return "heldout/" + name
	}
	return "dev/" + name
}

// MentionsDate reports whether the text has the date as 2026-12-22 or as its day
// and month name in any order, like "22 December", "22 Dec" or "December 22nd".
func MentionsDate(text string, date time.Time) bool {
	if strings.Contains(text, date.Format(time.DateOnly)) {
		return true
	}
	day := regexp.MustCompile(`\b` + strconv.Itoa(date.Day()) + `(st|nd|rd|th)?\b`)
	return day.MatchString(text) && strings.Contains(text, date.Format("Jan"))
}

// Markdown finds headings, bulleted and numbered lists, bold text and code, which
// a chat app shows as they are.
var Markdown = regexp.MustCompile("(?m)^\\s*(#|[-*] |\\d+[.)] )|\\*\\*|`")
