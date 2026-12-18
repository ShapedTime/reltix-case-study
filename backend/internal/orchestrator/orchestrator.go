package orchestrator

type Service struct {
}

func New() *Service {
	return &Service{}
}

func (s *Service) IngestInboundMessage(tenantID string, text string) error {

	return nil
}
