package help

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

type HelpHandler struct{}

func NewHelpHandler() *HelpHandler { return &HelpHandler{} }

func resolveRequestedTheme(r *http.Request) string {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("theme"))) {
	case "dark":
		return "dark"
	case "light":
		return "light"
	default:
		return ""
	}
}

func (h *HelpHandler) ServeIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = indexTmpl.Execute(w, struct {
		Topics []HelpTopic
		Theme  string
	}{Topics: topics, Theme: resolveRequestedTheme(r)})
}

func (h *HelpHandler) ServeTopic(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "topic")))
	if canonical, ok := aliasMap[slug]; ok {
		slug = canonical
	}
	t, ok := topicMap[slug]
	if !ok {
		h.ServeIndex(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = topicTmpl.Execute(w, struct {
		Topic HelpTopic
		All   []HelpTopic
		Theme string
	}{Topic: t, All: topics, Theme: resolveRequestedTheme(r)})
}
