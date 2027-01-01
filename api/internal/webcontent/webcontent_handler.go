package webcontent

import (
	"net/http"

	"billboard-backent/api/internal/platform/httpkit"
	"github.com/go-chi/chi/v5"
)

type WebContentHandler struct {
	store WebContentStore
}

func NewWebContentHandler(store WebContentStore) *WebContentHandler {
	if store == nil {
		store = NewMemoryWebContentStore()
	}
	return &WebContentHandler{store: store}
}

func ApplyPublicCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			h.Set("Cache-Control", "public, max-age=60")
		} else {
			h.Set("Cache-Control", "no-store")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *WebContentHandler) HandleGetFullBundle(w http.ResponseWriter, r *http.Request) {
	bundle, err := h.store.GetFullBundle(r.Context())
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "web_content_error", "Could not load public web content")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, bundle)
}

func (h *WebContentHandler) HandleListHelp(w http.ResponseWriter, r *http.Request) {
	cats, err := h.store.ListHelpCategories(r.Context())
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "help_categories_error", "Could not load help categories")
		return
	}
	articles, err := h.store.ListPublishedHelpArticles(r.Context())
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "help_articles_error", "Could not load help articles")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"categories": cats,
		"articles":   articles,
	})
}

func (h *WebContentHandler) HandleGetHelpArticle(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	article, ok, err := h.store.GetHelpArticleBySlugOrAlias(r.Context(), slug)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "help_article_error", "Could not load help article")
		return
	}
	if !ok {
		httpkit.WriteError(w, http.StatusNotFound, "not_found", "Help article not found")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"article": article,
	})
}

func (h *WebContentHandler) HandleListDocs(w http.ResponseWriter, r *http.Request) {
	docs, err := h.store.ListPublishedLegalDocuments(r.Context())
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "legal_docs_error", "Could not load legal documents")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"documents": docs,
	})
}

func (h *WebContentHandler) HandleGetDoc(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	doc, ok, err := h.store.GetLegalDocument(r.Context(), slug)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "legal_doc_error", "Could not load document")
		return
	}
	if !ok {
		httpkit.WriteError(w, http.StatusNotFound, "not_found", "Document not found")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"document": doc,
	})
}
