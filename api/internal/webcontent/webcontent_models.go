package webcontent

import (
	"context"
	"encoding/json"
	"time"
)

type HelpCategory struct {
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
}

type HelpStep struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type HelpSection struct {
	Heading string   `json:"heading"`
	Body    string   `json:"body"`
	Bullets []string `json:"bullets,omitempty"`
}

type HelpTroubleshootingItem struct {
	Issue string `json:"issue"`
	Fix   string `json:"fix"`
}

type HelpArticle struct {
	Slug            string                    `json:"slug"`
	Aliases         []string                  `json:"aliases,omitempty"`
	Category        string                    `json:"category"`
	CategorySlug    string                    `json:"category_slug"`
	IconKey         string                    `json:"icon_key"`
	Title           string                    `json:"title"`
	Summary         string                    `json:"summary"`
	ReadTime        string                    `json:"read_time"`
	UpdatedLabel    string                    `json:"updated_label"`
	InAppLocation   string                    `json:"in_app_location"`
	Steps           []HelpStep                `json:"steps,omitempty"`
	Sections        []HelpSection             `json:"sections"`
	PrivacyNote     string                    `json:"privacy_note"`
	Troubleshooting []HelpTroubleshootingItem `json:"troubleshooting,omitempty"`
	RelatedSlugs    []string                  `json:"related_slugs,omitempty"`
	SortOrder       int                       `json:"sort_order"`
	IsPublished     bool                      `json:"is_published"`
	UpdatedAt       time.Time                 `json:"updated_at,omitempty"`
}

type LegalHighlight struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type LegalSection struct {
	ID         string   `json:"id"`
	Heading    string   `json:"heading"`
	Paragraphs []string `json:"paragraphs"`
	Bullets    []string `json:"bullets,omitempty"`
}

type LegalDocument struct {
	Slug              string           `json:"slug"`
	DocType           string           `json:"doc_type"`
	Eyebrow           string           `json:"eyebrow"`
	Title             string           `json:"title"`
	Subtitle          string           `json:"subtitle"`
	EffectiveDate     string           `json:"effective_date"`
	LastUpdated       string           `json:"last_updated"`
	Version           string           `json:"version"`
	SummaryHighlights []LegalHighlight `json:"summary_highlights,omitempty"`
	Sections          []LegalSection   `json:"sections"`
	ContactEmail      string           `json:"contact_email"`
	IsPublished       bool             `json:"is_published"`
	UpdatedAt         time.Time        `json:"updated_at,omitempty"`
}

type SitePageContent struct {
	Slug        string          `json:"slug"`
	Title       string          `json:"title"`
	Payload     json.RawMessage `json:"payload"`
	IsPublished bool            `json:"is_published"`
	UpdatedAt   time.Time       `json:"updated_at,omitempty"`
}

type WebContentSeed struct {
	Categories     []HelpCategory    `json:"categories"`
	HelpArticles   []HelpArticle     `json:"help_articles"`
	LegalDocuments []LegalDocument   `json:"legal_documents"`
	SitePages      []SitePageContent `json:"site_pages"`
}

type WebContentBundle struct {
	Categories     []HelpCategory             `json:"categories"`
	HelpArticles   []HelpArticle              `json:"help_articles"`
	LegalDocuments map[string]LegalDocument   `json:"legal_documents"`
	SitePages      map[string]json.RawMessage `json:"site_pages"`
}

type WebContentStore interface {
	ListHelpCategories(ctx context.Context) ([]HelpCategory, error)
	ListPublishedHelpArticles(ctx context.Context) ([]HelpArticle, error)
	GetHelpArticleBySlugOrAlias(ctx context.Context, slug string) (HelpArticle, bool, error)
	ListPublishedLegalDocuments(ctx context.Context) ([]LegalDocument, error)
	GetLegalDocument(ctx context.Context, slug string) (LegalDocument, bool, error)
	GetSitePagesMap(ctx context.Context) (map[string]json.RawMessage, error)
	GetFullBundle(ctx context.Context) (WebContentBundle, error)
	SeedMissingContent(ctx context.Context, seed WebContentSeed) (int, error)
}
