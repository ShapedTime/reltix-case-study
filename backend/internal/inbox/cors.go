package inbox

import "net/http"

// allowFrontend lets the web frontend, which is served from another origin,
// read the handler's responses. The headers are set before the handler runs, so
// they are on error responses too.
func (s *Service) allowFrontend(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", s.cfg.FrontendOrigin)
		w.Header().Set("Access-Control-Allow-Headers", managerIDHeader)
		next(w, r)
	}
}

// handlePreflight answers the OPTIONS request that browsers send before a
// cross-origin request with a custom header, here X-Manager-ID.
func handlePreflight(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
