package help

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

type HelpHandler struct{}

func NewHelpHandler() *HelpHandler { return &HelpHandler{} }

func (h *HelpHandler) ServeIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = indexTmpl.Execute(w, struct {
		Topics []HelpTopic
	}{Topics: topics})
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
	}{Topic: t, All: topics})
}
