package help

import (
	"net/http"
	"strings"

	"billboard-backent/api/internal/webcontent"
	"github.com/go-chi/chi/v5"
)

type HelpHandler struct {
	store webcontent.WebContentStore
}

func NewHelpHandler(store ...webcontent.WebContentStore) *HelpHandler {
	var s webcontent.WebContentStore
	if len(store) > 0 {
		s = store[0]
	}
	return &HelpHandler{store: s}
}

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

func (h *HelpHandler) allTopics(r *http.Request) []HelpTopic {
	if h.store != nil {
		if articles, err := h.store.ListPublishedHelpArticles(r.Context()); err == nil && len(articles) > 0 {
			out := make([]HelpTopic, 0, len(articles))
			for _, a := range articles {
				out = append(out, articleToTopic(a))
			}
			return out
		}
	}
	return topics
}

func (h *HelpHandler) ServeIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = indexTmpl.Execute(w, struct {
		Topics []HelpTopic
		Theme  string
	}{Topics: h.allTopics(r), Theme: resolveRequestedTheme(r)})
}

func (h *HelpHandler) ServeTopic(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "topic")))
	if h.store != nil {
		if a, ok, err := h.store.GetHelpArticleBySlugOrAlias(r.Context(), slug); err == nil && ok {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_ = topicTmpl.Execute(w, struct {
				Topic HelpTopic
				All   []HelpTopic
				Theme string
			}{Topic: articleToTopic(a), All: h.allTopics(r), Theme: resolveRequestedTheme(r)})
			return
		}
	}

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
	}{Topic: t, All: h.allTopics(r), Theme: resolveRequestedTheme(r)})
}

func articleToTopic(a webcontent.HelpArticle) HelpTopic {
	steps := make([]HelpStep, 0, len(a.Steps))
	for _, st := range a.Steps {
		steps = append(steps, HelpStep{Title: st.Title, Detail: st.Detail})
	}
	var bullets []string
	for _, sec := range a.Sections {
		if len(sec.Bullets) > 0 {
			bullets = append(bullets, sec.Bullets...)
		} else if strings.TrimSpace(sec.Body) != "" {
			bullets = append(bullets, sec.Heading+": "+sec.Body)
		}
	}
	return HelpTopic{
		Slug:     a.Slug,
		Category: a.Category,
		InApp:    a.InAppLocation,
		Title:    a.Title,
		Summary:  a.Summary,
		Steps:    steps,
		Bullets:  bullets,
		Privacy:  a.PrivacyNote,
		ReadTime: a.ReadTime,
	}
}
