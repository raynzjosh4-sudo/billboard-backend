package webcontent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

type MemoryWebContentStore struct {
	mu         sync.RWMutex
	categories []HelpCategory
	articles   []HelpArticle
	docs       map[string]LegalDocument
	sitePages  map[string]json.RawMessage
}

func NewMemoryWebContentStore() *MemoryWebContentStore {
	s := &MemoryWebContentStore{
		docs:      make(map[string]LegalDocument),
		sitePages: make(map[string]json.RawMessage),
	}
	if seed, err := DefaultSeed(); err == nil {
		_, _ = s.SeedMissingContent(context.Background(), seed)
	}
	return s
}

func (s *MemoryWebContentStore) ListHelpCategories(_ context.Context) ([]HelpCategory, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]HelpCategory, len(s.categories))
	copy(out, s.categories)
	return out, nil
}

func (s *MemoryWebContentStore) ListPublishedHelpArticles(_ context.Context) ([]HelpArticle, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]HelpArticle, 0, len(s.articles))
	for _, a := range s.articles {
		if a.IsPublished {
			out = append(out, a)
		}
	}
	return out, nil
}

func (s *MemoryWebContentStore) GetHelpArticleBySlugOrAlias(_ context.Context, slug string) (HelpArticle, bool, error) {
	clean := strings.ToLower(strings.TrimSpace(slug))
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, a := range s.articles {
		if !a.IsPublished {
			continue
		}
		if strings.EqualFold(a.Slug, clean) {
			return a, true, nil
		}
		for _, alias := range a.Aliases {
			if strings.EqualFold(alias, clean) {
				return a, true, nil
			}
		}
	}
	return HelpArticle{}, false, nil
}

func (s *MemoryWebContentStore) ListPublishedLegalDocuments(_ context.Context) ([]LegalDocument, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]LegalDocument, 0, len(s.docs))
	for _, d := range s.docs {
		if d.IsPublished {
			out = append(out, d)
		}
	}
	return out, nil
}

func (s *MemoryWebContentStore) GetLegalDocument(_ context.Context, slug string) (LegalDocument, bool, error) {
	clean := strings.ToLower(strings.TrimSpace(slug))
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.docs[clean]
	if !ok || !d.IsPublished {
		return LegalDocument{}, false, nil
	}
	return d, true, nil
}

func (s *MemoryWebContentStore) GetSitePagesMap(_ context.Context) (map[string]json.RawMessage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]json.RawMessage, len(s.sitePages))
	for k, v := range s.sitePages {
		out[k] = v
	}
	return out, nil
}

func (s *MemoryWebContentStore) GetFullBundle(ctx context.Context) (WebContentBundle, error) {
	cats, _ := s.ListHelpCategories(ctx)
	arts, _ := s.ListPublishedHelpArticles(ctx)
	docsList, _ := s.ListPublishedLegalDocuments(ctx)
	docsMap := make(map[string]LegalDocument, len(docsList))
	for _, d := range docsList {
		docsMap[d.Slug] = d
	}
	pages, _ := s.GetSitePagesMap(ctx)
	return WebContentBundle{
		Categories:     cats,
		HelpArticles:   arts,
		LegalDocuments: docsMap,
		SitePages:      pages,
	}, nil
}

func (s *MemoryWebContentStore) SeedMissingContent(_ context.Context, seed WebContentSeed) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	inserted := 0

	catSeen := make(map[string]bool, len(s.categories))
	for _, c := range s.categories {
		catSeen[c.Slug] = true
	}
	for _, c := range seed.Categories {
		if !catSeen[c.Slug] {
			s.categories = append(s.categories, c)
			catSeen[c.Slug] = true
			inserted++
		}
	}

	artSeen := make(map[string]bool, len(s.articles))
	for _, a := range s.articles {
		artSeen[a.Slug] = true
	}
	for _, a := range seed.HelpArticles {
		if !artSeen[a.Slug] {
			a.UpdatedAt = now
			s.articles = append(s.articles, a)
			artSeen[a.Slug] = true
			inserted++
		}
	}

	for _, d := range seed.LegalDocuments {
		if _, exists := s.docs[d.Slug]; !exists {
			d.UpdatedAt = now
			s.docs[d.Slug] = d
			inserted++
		}
	}

	for _, sp := range seed.SitePages {
		if _, exists := s.sitePages[sp.Slug]; !exists {
			s.sitePages[sp.Slug] = sp.Payload
			inserted++
		}
	}
	return inserted, nil
}
