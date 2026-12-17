package router

import (
	"net/http"
	"strings"
)

// Group registers routes on a mux, all under one prefix.
type Group struct {
	mux    *http.ServeMux
	prefix string
}

func NewGroup(mux *http.ServeMux, prefix string) *Group {
	return &Group{mux: mux, prefix: prefix}
}

// HandleFunc accepts "METHOD /path" or "/path".
func (g *Group) HandleFunc(pattern string, h http.HandlerFunc) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		method, path = "", pattern
	}
	if !strings.HasPrefix(path, "/") {
		panic("router: path must start with /: " + pattern)
	}
	g.mux.HandleFunc(strings.TrimSpace(method+" "+g.prefix+path), h)
}
