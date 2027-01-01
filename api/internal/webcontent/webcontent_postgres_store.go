package webcontent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresWebContentStore struct {
	pool *pgxpool.Pool
}

func NewPostgresWebContentStore(pool *pgxpool.Pool) *PostgresWebContentStore {
	return &PostgresWebContentStore{pool: pool}
}

func (s *PostgresWebContentStore) EnsureSchemaAndSeed(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS public.help_categories (
			slug text PRIMARY KEY,
			title text NOT NULL,
			description text NOT NULL,
			sort_order integer NOT NULL DEFAULT 0,
			updated_at timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS public.help_articles (
			slug text PRIMARY KEY,
			aliases text[] NOT NULL DEFAULT '{}'::text[],
			category text NOT NULL,
			category_slug text NOT NULL REFERENCES public.help_categories(slug) ON UPDATE CASCADE,
			icon_key text NOT NULL,
			title text NOT NULL,
			summary text NOT NULL,
			read_time text NOT NULL,
			updated_label text NOT NULL,
			in_app_location text NOT NULL,
			steps jsonb NOT NULL DEFAULT '[]'::jsonb,
			sections jsonb NOT NULL DEFAULT '[]'::jsonb,
			privacy_note text NOT NULL DEFAULT '',
			troubleshooting jsonb NOT NULL DEFAULT '[]'::jsonb,
			related_slugs text[] NOT NULL DEFAULT '{}'::text[],
			sort_order integer NOT NULL DEFAULT 0,
			is_published boolean NOT NULL DEFAULT true,
			updated_at timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_help_articles_category ON public.help_articles (category_slug, sort_order)`,
		`CREATE INDEX IF NOT EXISTS idx_help_articles_published ON public.help_articles (is_published, sort_order)`,
		`CREATE TABLE IF NOT EXISTS public.legal_documents (
			slug text PRIMARY KEY,
			doc_type text NOT NULL,
			eyebrow text NOT NULL,
			title text NOT NULL,
			subtitle text NOT NULL,
			effective_date text NOT NULL,
			last_updated text NOT NULL,
			version text NOT NULL DEFAULT '1.0',
			summary_highlights jsonb NOT NULL DEFAULT '[]'::jsonb,
			sections jsonb NOT NULL DEFAULT '[]'::jsonb,
			contact_email text NOT NULL,
			is_published boolean NOT NULL DEFAULT true,
			updated_at timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS public.site_pages_content (
			slug text PRIMARY KEY,
			title text NOT NULL,
			payload jsonb NOT NULL DEFAULT '{}'::jsonb,
			is_published boolean NOT NULL DEFAULT true,
			updated_at timestamptz NOT NULL DEFAULT now()
		)`,
		`ALTER TABLE public.help_categories ENABLE ROW LEVEL SECURITY`,
		`ALTER TABLE public.help_articles ENABLE ROW LEVEL SECURITY`,
		`ALTER TABLE public.legal_documents ENABLE ROW LEVEL SECURITY`,
		`ALTER TABLE public.site_pages_content ENABLE ROW LEVEL SECURITY`,
		`DROP POLICY IF EXISTS "Public read help categories" ON public.help_categories`,
		`CREATE POLICY "Public read help categories" ON public.help_categories FOR SELECT USING (true)`,
		`DROP POLICY IF EXISTS "Public read published help articles" ON public.help_articles`,
		`CREATE POLICY "Public read published help articles" ON public.help_articles FOR SELECT USING (is_published = true)`,
		`DROP POLICY IF EXISTS "Public read published legal documents" ON public.legal_documents`,
		`CREATE POLICY "Public read published legal documents" ON public.legal_documents FOR SELECT USING (is_published = true)`,
		`DROP POLICY IF EXISTS "Public read published site pages" ON public.site_pages_content`,
		`CREATE POLICY "Public read published site pages" ON public.site_pages_content FOR SELECT USING (is_published = true)`,
		`GRANT SELECT ON public.help_categories, public.help_articles, public.legal_documents, public.site_pages_content TO anon, authenticated`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	seed, err := DefaultSeed()
	if err != nil {
		return err
	}
	_, err = s.SeedMissingContent(ctx, seed)
	return err
}

func (s *PostgresWebContentStore) SeedMissingContent(ctx context.Context, seed WebContentSeed) (int, error) {
	return s.writeSeed(ctx, seed, false)
}

func (s *PostgresWebContentStore) UpsertSeedContent(ctx context.Context, seed WebContentSeed) (int, error) {
	return s.writeSeed(ctx, seed, true)
}

func (s *PostgresWebContentStore) writeSeed(ctx context.Context, seed WebContentSeed, upsert bool) (int, error) {
	count := 0

	catConflict := "DO NOTHING"
	if upsert {
		catConflict = "DO UPDATE SET title = EXCLUDED.title, description = EXCLUDED.description, sort_order = EXCLUDED.sort_order, updated_at = now()"
	}
	for _, c := range seed.Categories {
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO public.help_categories (slug, title, description, sort_order)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (slug) `+catConflict,
			c.Slug, c.Title, c.Description, c.SortOrder,
		)
		if err != nil {
			return count, err
		}
		count += int(tag.RowsAffected())
	}

	artConflict := "DO NOTHING"
	if upsert {
		artConflict = `DO UPDATE SET
			aliases = EXCLUDED.aliases,
			category = EXCLUDED.category,
			category_slug = EXCLUDED.category_slug,
			icon_key = EXCLUDED.icon_key,
			title = EXCLUDED.title,
			summary = EXCLUDED.summary,
			read_time = EXCLUDED.read_time,
			updated_label = EXCLUDED.updated_label,
			in_app_location = EXCLUDED.in_app_location,
			steps = EXCLUDED.steps,
			sections = EXCLUDED.sections,
			privacy_note = EXCLUDED.privacy_note,
			troubleshooting = EXCLUDED.troubleshooting,
			related_slugs = EXCLUDED.related_slugs,
			sort_order = EXCLUDED.sort_order,
			updated_at = now()`
	}
	for _, a := range seed.HelpArticles {
		stepsJSON, _ := json.Marshal(a.Steps)
		sectionsJSON, _ := json.Marshal(a.Sections)
		troubleJSON, _ := json.Marshal(a.Troubleshooting)
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO public.help_articles (
				slug, aliases, category, category_slug, icon_key, title, summary,
				read_time, updated_label, in_app_location, steps, sections,
				privacy_note, troubleshooting, related_slugs, sort_order, is_published
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12::jsonb,$13,$14::jsonb,$15,$16,true)
			ON CONFLICT (slug) `+artConflict,
			a.Slug, nonNilSlice(a.Aliases), a.Category, a.CategorySlug, a.IconKey,
			a.Title, a.Summary, a.ReadTime, a.UpdatedLabel, a.InAppLocation,
			string(stepsJSON), string(sectionsJSON), a.PrivacyNote,
			string(troubleJSON), nonNilSlice(a.RelatedSlugs), a.SortOrder,
		)
		if err != nil {
			return count, err
		}
		count += int(tag.RowsAffected())
	}

	docConflict := "DO NOTHING"
	if upsert {
		docConflict = `DO UPDATE SET
			doc_type = EXCLUDED.doc_type,
			eyebrow = EXCLUDED.eyebrow,
			title = EXCLUDED.title,
			subtitle = EXCLUDED.subtitle,
			effective_date = EXCLUDED.effective_date,
			last_updated = EXCLUDED.last_updated,
			version = EXCLUDED.version,
			summary_highlights = EXCLUDED.summary_highlights,
			sections = EXCLUDED.sections,
			contact_email = EXCLUDED.contact_email,
			updated_at = now()`
	}
	for _, d := range seed.LegalDocuments {
		highlightsJSON, _ := json.Marshal(d.SummaryHighlights)
		sectionsJSON, _ := json.Marshal(d.Sections)
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO public.legal_documents (
				slug, doc_type, eyebrow, title, subtitle, effective_date,
				last_updated, version, summary_highlights, sections, contact_email, is_published
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11,true)
			ON CONFLICT (slug) `+docConflict,
			d.Slug, d.DocType, d.Eyebrow, d.Title, d.Subtitle, d.EffectiveDate,
			d.LastUpdated, d.Version, string(highlightsJSON), string(sectionsJSON), d.ContactEmail,
		)
		if err != nil {
			return count, err
		}
		count += int(tag.RowsAffected())
	}

	pageConflict := "DO NOTHING"
	if upsert {
		pageConflict = "DO UPDATE SET title = EXCLUDED.title, payload = EXCLUDED.payload, updated_at = now()"
	}
	for _, sp := range seed.SitePages {
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO public.site_pages_content (slug, title, payload, is_published)
			VALUES ($1, $2, $3::jsonb, true)
			ON CONFLICT (slug) `+pageConflict,
			sp.Slug, sp.Title, string(sp.Payload),
		)
		if err != nil {
			return count, err
		}
		count += int(tag.RowsAffected())
	}
	return count, nil
}

func (s *PostgresWebContentStore) ListHelpCategories(ctx context.Context) ([]HelpCategory, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT slug, title, description, sort_order
		FROM public.help_categories
		ORDER BY sort_order ASC, slug ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []HelpCategory
	for rows.Next() {
		var c HelpCategory
		if err := rows.Scan(&c.Slug, &c.Title, &c.Description, &c.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *PostgresWebContentStore) ListPublishedHelpArticles(ctx context.Context) ([]HelpArticle, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT slug, aliases, category, category_slug, icon_key, title, summary,
		       read_time, updated_label, in_app_location, steps, sections,
		       privacy_note, troubleshooting, related_slugs, sort_order, is_published, updated_at
		FROM public.help_articles
		WHERE is_published = true
		ORDER BY sort_order ASC, slug ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []HelpArticle
	for rows.Next() {
		a, err := scanHelpArticle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *PostgresWebContentStore) GetHelpArticleBySlugOrAlias(ctx context.Context, slug string) (HelpArticle, bool, error) {
	clean := strings.ToLower(strings.TrimSpace(slug))
	if clean == "" {
		return HelpArticle{}, false, nil
	}
	row := s.pool.QueryRow(ctx, `
		SELECT slug, aliases, category, category_slug, icon_key, title, summary,
		       read_time, updated_label, in_app_location, steps, sections,
		       privacy_note, troubleshooting, related_slugs, sort_order, is_published, updated_at
		FROM public.help_articles
		WHERE is_published = true AND (lower(slug) = $1 OR $1 = ANY(aliases))
		LIMIT 1
	`, clean)
	a, err := scanHelpArticle(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return HelpArticle{}, false, nil
		}
		return HelpArticle{}, false, err
	}
	return a, true, nil
}

func (s *PostgresWebContentStore) ListPublishedLegalDocuments(ctx context.Context) ([]LegalDocument, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT slug, doc_type, eyebrow, title, subtitle, effective_date,
		       last_updated, version, summary_highlights, sections, contact_email, is_published, updated_at
		FROM public.legal_documents
		WHERE is_published = true
		ORDER BY slug ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LegalDocument
	for rows.Next() {
		d, err := scanLegalDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PostgresWebContentStore) GetLegalDocument(ctx context.Context, slug string) (LegalDocument, bool, error) {
	clean := strings.ToLower(strings.TrimSpace(slug))
	if clean == "" {
		return LegalDocument{}, false, nil
	}
	row := s.pool.QueryRow(ctx, `
		SELECT slug, doc_type, eyebrow, title, subtitle, effective_date,
		       last_updated, version, summary_highlights, sections, contact_email, is_published, updated_at
		FROM public.legal_documents
		WHERE is_published = true AND lower(slug) = $1
		LIMIT 1
	`, clean)
	d, err := scanLegalDocument(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LegalDocument{}, false, nil
		}
		return LegalDocument{}, false, err
	}
	return d, true, nil
}

func (s *PostgresWebContentStore) GetSitePagesMap(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT slug, payload
		FROM public.site_pages_content
		WHERE is_published = true
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]json.RawMessage)
	for rows.Next() {
		var slug string
		var raw []byte
		if err := rows.Scan(&slug, &raw); err != nil {
			return nil, err
		}
		out[slug] = json.RawMessage(raw)
	}
	return out, rows.Err()
}

func (s *PostgresWebContentStore) GetFullBundle(ctx context.Context) (WebContentBundle, error) {
	cats, err := s.ListHelpCategories(ctx)
	if err != nil {
		return WebContentBundle{}, err
	}
	arts, err := s.ListPublishedHelpArticles(ctx)
	if err != nil {
		return WebContentBundle{}, err
	}
	docsList, err := s.ListPublishedLegalDocuments(ctx)
	if err != nil {
		return WebContentBundle{}, err
	}
	docsMap := make(map[string]LegalDocument, len(docsList))
	for _, d := range docsList {
		docsMap[d.Slug] = d
	}
	pages, err := s.GetSitePagesMap(ctx)
	if err != nil {
		return WebContentBundle{}, err
	}
	return WebContentBundle{
		Categories:     cats,
		HelpArticles:   arts,
		LegalDocuments: docsMap,
		SitePages:      pages,
	}, nil
}

func scanHelpArticle(scanner interface{ Scan(dest ...any) error }) (HelpArticle, error) {
	var a HelpArticle
	var stepsRaw, sectionsRaw, troubleRaw []byte
	var updatedAt time.Time
	err := scanner.Scan(
		&a.Slug, &a.Aliases, &a.Category, &a.CategorySlug, &a.IconKey, &a.Title, &a.Summary,
		&a.ReadTime, &a.UpdatedLabel, &a.InAppLocation, &stepsRaw, &sectionsRaw,
		&a.PrivacyNote, &troubleRaw, &a.RelatedSlugs, &a.SortOrder, &a.IsPublished, &updatedAt,
	)
	if err != nil {
		return HelpArticle{}, err
	}
	a.UpdatedAt = updatedAt
	_ = json.Unmarshal(stepsRaw, &a.Steps)
	_ = json.Unmarshal(sectionsRaw, &a.Sections)
	_ = json.Unmarshal(troubleRaw, &a.Troubleshooting)
	return a, nil
}

func scanLegalDocument(scanner interface{ Scan(dest ...any) error }) (LegalDocument, error) {
	var d LegalDocument
	var highlightsRaw, sectionsRaw []byte
	var updatedAt time.Time
	err := scanner.Scan(
		&d.Slug, &d.DocType, &d.Eyebrow, &d.Title, &d.Subtitle, &d.EffectiveDate,
		&d.LastUpdated, &d.Version, &highlightsRaw, &sectionsRaw, &d.ContactEmail, &d.IsPublished, &updatedAt,
	)
	if err != nil {
		return LegalDocument{}, err
	}
	d.UpdatedAt = updatedAt
	_ = json.Unmarshal(highlightsRaw, &d.SummaryHighlights)
	_ = json.Unmarshal(sectionsRaw, &d.Sections)
	return d, nil
}

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
