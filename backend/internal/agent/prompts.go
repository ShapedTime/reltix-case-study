package agent

import (
	"embed"
	"fmt"
	"strings"
	"text/template"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
)

//go:embed prompts/*.md
var promptFiles embed.FS

var promptTemplates = template.Must(template.ParseFS(promptFiles, "prompts/*.md"))

// promptData holds the words that the prompts and the code must agree on. It
// never holds tenant data, which goes into an agent's input instead.
var promptData = struct {
	NoMatch, NoCategory            string
	Repair, GeneralInfo, Emergency inquiry.Category
	NeedsManager, Resolved         inquiry.Status
}{
	NoMatch:      noMatch,
	NoCategory:   noCategory,
	Repair:       inquiry.CategoryRepair,
	GeneralInfo:  inquiry.CategoryGeneralInfo,
	Emergency:    inquiry.CategoryEmergency,
	NeedsManager: inquiry.StatusNeedsManager,
	Resolved:     inquiry.StatusResolved,
}

// renderPrompt returns the prompt in prompts/ with its placeholders and the files
// it includes filled in. It panics if the prompt is broken, so call it only to
// initialize package variables: then a broken prompt stops the server at startup.
func renderPrompt(file string) string {
	var prompt strings.Builder
	if err := promptTemplates.ExecuteTemplate(&prompt, file, promptData); err != nil {
		panic(fmt.Sprintf("render prompt %s: %v", file, err))
	}
	return strings.TrimSpace(prompt.String())
}
