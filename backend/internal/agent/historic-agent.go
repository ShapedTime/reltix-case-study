package agent

import "uuid"

// historicAgent holds LLM SDK, agent configurations and agent instructions for matching messages to past inquiries.
type historicAgent struct {
}

func NewHistoricAgent() *historicAgent {
	return &historicAgent{}
}

func (s *historicAgent) MatchMessageToPastInquiries(text string, inquiries []inquirySummary) (uuid.UUID, error) {

	return uuid.Nil(), nil
}
