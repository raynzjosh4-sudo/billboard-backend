package help

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

type HelpTopic struct {
	Slug     string
	Title    string
	Summary  string
	Bullets  []string
	Privacy  string
}

var topics = []HelpTopic{
	{
		Slug:    "bells",
		Title:   "How Bells Work",
		Summary: "Bells let you exchange contact info, quick pings, locations, or replies privately without exposing your phone number or email on your profile.",
		Bullets: []string{
			"Ring a Bell on a creator's profile or status to request WhatsApp, Phone, Email, Snapchat, Instagram, or Location.",
			"Recipients stay completely private until they tap Agree & Save or Send mine.",
			"Every Bell automatically expires after 24 hours (or when its linked status expires).",
		},
		Privacy: "Your phone number and email are never shown publicly on Billboard. Only you choose who receives them.",
	},
	{
		Slug:    "status-privacy",
		Title:   "Status Privacy",
		Summary: "Choose who can view each status you share before posting. Your default audience applies automatically to new photos, videos, voice notes, and text statuses.",
		Bullets: []string{
			"Public: Anyone on Billboard can discover your status in their Updates feed.",
			"Followers: Only people who follow your account can see your status.",
			"Close friends: Share privately with your trusted circle.",
		},
		Privacy: "You can override your default audience on any individual status inside the Share sheet right before posting.",
	},
	{
		Slug:    "linked-accounts",
		Title:   "Linked Sign-In Methods",
		Summary: "Linking more than one sign-in method keeps your account recoverable even if you switch phones, lose your SIM card, or change email providers.",
		Bullets: []string{
			"Link Google for fast one-tap sign-in across Android devices.",
			"Link your Email address to receive 6-digit login and recovery codes.",
			"Link your Phone number so friends can find you when they sync contacts.",
		},
		Privacy: "Your linked email address and phone number are encrypted and never displayed to other users.",
	},
	{
		Slug:    "contact-sync",
		Title:   "Contact Sync & Privacy",
		Summary: "Find friends who already use Billboard while keeping your address book private.",
		Bullets: []string{
			"Phone numbers and emails are converted to irreversible SHA-256 hashes right on your phone.",
			"Billboard never uploads contact names or raw phone numbers to our servers.",
			"Matches appear inside your status loop and Updates feed so you can follow people you know.",
		},
		Privacy: "You can clear your synced contact hashes anytime in Settings.",
	},
	{
		Slug:    "mentions",
		Title:   "Private Status Mentions",
		Summary: "Tag up to 5 people on a status to let them know privately without cluttering your post.",
		Bullets: []string{
			"Mentioned people receive a private notification when your status goes live.",
			"Mentions help bring friends into conversations around your photos, videos, and voice notes.",
			"Only real Billboard accounts you select receive the mention alert.",
		},
		Privacy: "Private mentions do not expose your contact details or change your audience setting.",
	},
	{
		Slug:    "status-insights",
		Title:   "Status Views & Insights",
		Summary: "Understand how others interact with your active 24-hour statuses in real time.",
		Bullets: []string{
			"Your own views, reactions, and profile visits are never counted in your stats.",
			"Tap the counters pill on your Profile status deck to filter views, reactions, comments, replies, and shares.",
			"Counts update automatically in batches so popular statuses stay fast and reliable.",
		},
		Privacy: "Only the owner of a status can see the list of people who viewed or interacted with it.",
	},
	{
		Slug:    "comments",
		Title:   "Comments & Replies",
		Summary: "Join public conversations under active 24-hour statuses with threaded replies, quick emojis, edits, and creator moderation.",
		Bullets: []string{
			"Swipe right on any comment (or tap Reply) to quote and reply directly inside its thread.",
			"Double-tap a comment to like it, or long-press for Copy, Edit (within 15 minutes), Pin, Delete, or Report.",
			"Use public comments for open discussion and ring a Bell when you want to exchange contact details privately.",
		},
		Privacy: "Comments follow the audience of the status they belong to. Blocked users and comments you report are hidden from your view.",
	},
	{
		Slug:    "about",
		Title:   "About Billboard",
		Summary: "Billboard is a status-first social app built for fast, expressive 24-hour updates and private two-way connections via Bells.",
		Bullets: []string{
			"Share photos, videos, collages, voice notes, and styled text with stickers, music, and captions.",
			"Swipe vertically between Updates, full-screen Statuses, and your Profile deck.",
			"Built offline-first so your posts and profile open instantaneously even on slow networks.",
		},
		Privacy: "Designed with privacy-first defaults and ephemeral 24-hour lifecycles.",
	},
}

var topicMap = func() map[string]HelpTopic {
	m := make(map[string]HelpTopic, len(topics))
	for _, t := range topics {
		m[t.Slug] = t
	}
	return m
}()

var indexTmpl = template.Must(template.New("help_index").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Billboard Help Center</title>
<style>
:root{color-scheme:light dark;--bg:#fff;--card:#f3f6fa;--fg:#0f172a;--muted:#475569;--accent:#1877f2;--border:#e2e8f0}
@media (prefers-color-scheme:dark){:root{--bg:#0b141a;--card:#111b21;--fg:#e9edef;--muted:#8696a0;--accent:#4c9aff;--border:#202c33}}
*{box-sizing:border-box}body{margin:0;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:var(--bg);color:var(--fg);line-height:1.55}
.wrap{max-width:680px;margin:0 auto;padding:28px 20px 56px}
.brand{display:inline-flex;align-items:center;gap:8px;color:var(--accent);font-weight:700;font-size:14px;letter-spacing:.02em;text-transform:uppercase}
h1{font-size:28px;margin:10px 0 8px}p.sub{color:var(--muted);margin:0 0 24px}
a.card{display:block;text-decoration:none;color:inherit;background:var(--card);border:1px solid var(--border);border-radius:14px;padding:16px 18px;margin-bottom:12px}
a.card strong{display:block;font-size:16px;margin-bottom:4px;color:var(--accent)}
a.card span{font-size:14px;color:var(--muted)}
</style>
</head>
<body><main class="wrap">
<div class="brand">Billboard Help Center</div>
<h1>How can we help?</h1>
<p class="sub">Learn how statuses, Bells, privacy settings, and account recovery work on Billboard.</p>
{{range .}}<a class="card" href="/help/{{.Slug}}"><strong>{{.Title}}</strong><span>{{.Summary}}</span></a>{{end}}
</main></body></html>`))

var topicTmpl = template.Must(template.New("help_topic").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} · Billboard Help</title>
<style>
:root{color-scheme:light dark;--bg:#fff;--card:#f3f6fa;--fg:#0f172a;--muted:#475569;--accent:#1877f2;--border:#e2e8f0}
@media (prefers-color-scheme:dark){:root{--bg:#0b141a;--card:#111b21;--fg:#e9edef;--muted:#8696a0;--accent:#4c9aff;--border:#202c33}}
*{box-sizing:border-box}body{margin:0;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:var(--bg);color:var(--fg);line-height:1.6}
.wrap{max-width:680px;margin:0 auto;padding:24px 20px 56px}
a.back{color:var(--accent);text-decoration:none;font-size:14px;font-weight:600}
h1{font-size:28px;margin:16px 0 10px}p.lead{font-size:16px;color:var(--muted);margin:0 0 22px}
ul{background:var(--card);border:1px solid var(--border);border-radius:14px;padding:18px 18px 18px 36px;margin:0 0 20px}
li{margin-bottom:10px}li:last-child{margin-bottom:0}
.privacy{border-left:4px solid var(--accent);background:var(--card);padding:14px 16px;border-radius:0 12px 12px 0;font-size:14px}
.privacy strong{display:block;margin-bottom:4px}
</style>
</head>
<body><main class="wrap">
<a class="back" href="/help">← All Help Topics</a>
<h1>{{.Title}}</h1>
<p class="lead">{{.Summary}}</p>
<ul>{{range .Bullets}}<li>{{.}}</li>{{end}}</ul>
<div class="privacy"><strong>Privacy &amp; Control</strong>{{.Privacy}}</div>
</main></body></html>`))

type HelpHandler struct{}

func NewHelpHandler() *HelpHandler { return &HelpHandler{} }

func (h *HelpHandler) ServeIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = indexTmpl.Execute(w, topics)
}

func (h *HelpHandler) ServeTopic(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "topic")))
	t, ok := topicMap[slug]
	if !ok {
		h.ServeIndex(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = topicTmpl.Execute(w, t)
}
