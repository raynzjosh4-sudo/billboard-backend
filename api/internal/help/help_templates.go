package help

import "html/template"

const sharedCSS = `
:root{color-scheme:light dark;--bg:#fcf8f2;--surface:#ffffff;--soft:#f4f6f9;--fg:#111b21;--muted:#52606d;--accent:#1877f2;--accent-soft:#e6f1ff;--green:#00a884;--green-bg:#eefaf6;--green-fg:#006b54;--border:rgba(17,27,33,0.10)}
:root[data-theme="light"]{color-scheme:light;--bg:#fcf8f2;--surface:#ffffff;--soft:#f4f6f9;--fg:#111b21;--muted:#52606d;--accent:#1877f2;--accent-soft:#e6f1ff;--green:#00a884;--green-bg:#eefaf6;--green-fg:#006b54;--border:rgba(17,27,33,0.10)}
@media (prefers-color-scheme:dark){:root:not([data-theme="light"]){--bg:#0b141a;--surface:#111b21;--soft:#182229;--fg:#e9edef;--muted:#8696a0;--accent:#4c9aff;--accent-soft:rgba(76,154,255,0.16);--green:#00a884;--green-bg:rgba(0,168,132,0.14);--green-fg:#53dfbf;--border:rgba(233,237,239,0.12)}}
:root[data-theme="dark"]{color-scheme:dark;--bg:#0b141a;--surface:#111b21;--soft:#182229;--fg:#e9edef;--muted:#8696a0;--accent:#4c9aff;--accent-soft:rgba(76,154,255,0.16);--green:#00a884;--green-bg:rgba(0,168,132,0.14);--green-fg:#53dfbf;--border:rgba(233,237,239,0.12)}
*{box-sizing:border-box}
body{margin:0;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:var(--bg);color:var(--fg);line-height:1.6}
a{color:inherit}
.topbar{position:sticky;top:0;z-index:20;background:var(--surface);border-bottom:1px solid var(--border);backdrop-filter:blur(10px)}
.topbar-inner{max-width:1120px;margin:0 auto;padding:12px 20px;display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap}
.brand-row{display:flex;align-items:center;gap:10px;text-decoration:none}
.brand-dot{width:28px;height:28px;border-radius:8px;background:var(--accent);color:#fff;font-weight:800;font-size:15px;display:inline-flex;align-items:center;justify-content:center}
.brand-name{font-weight:700;font-size:16px;letter-spacing:-0.02em}
.sub-pill{font-size:12px;font-weight:600;color:var(--accent);background:var(--accent-soft);padding:3px 10px;border-radius:999px}
.nav-links{display:flex;align-items:center;gap:10px;flex-wrap:wrap}
.btn-ghost{text-decoration:none;font-size:13px;font-weight:600;padding:7px 14px;border-radius:999px;background:var(--soft);color:var(--fg)}
.btn-primary{text-decoration:none;font-size:13px;font-weight:600;padding:7px 16px;border-radius:999px;background:var(--accent);color:#fff}
.hero{background:linear-gradient(180deg,var(--bg) 0%,var(--soft) 100%);border-bottom:1px solid var(--border);padding:36px 20px 32px;text-align:center}
.hero-inner{max-width:720px;margin:0 auto}
.hero h1{margin:8px 0 8px;font-size:32px;line-height:1.12;letter-spacing:-0.03em}
.hero p{margin:0 auto;max-width:560px;color:var(--muted);font-size:15.5px}
.wrap{max-width:1120px;margin:0 auto;padding:28px 20px 56px}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(270px,1fr));gap:14px}
.card{display:flex;flex-direction:column;text-decoration:none;background:var(--surface);border:1px solid var(--border);border-radius:18px;padding:18px}
.card:hover{border-color:var(--accent)}
.tag{font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:.04em;color:var(--accent)}
.card h2{margin:8px 0 6px;font-size:16.5px}
.card p{margin:0;color:var(--muted);font-size:13.5px;flex:1}
.card .more{margin-top:12px;font-size:12.5px;font-weight:600;color:var(--accent)}
.article-layout{display:grid;grid-template-columns:1fr;gap:24px}
@media (min-width:860px){.article-layout{grid-template-columns:240px 1fr}}
.sidebar{background:var(--surface);border:1px solid var(--border);border-radius:18px;padding:12px;height:fit-content}
.side-link{display:block;text-decoration:none;padding:8px 12px;border-radius:10px;font-size:13.5px;color:var(--muted)}
.side-link:hover,.side-link.active{background:var(--accent-soft);color:var(--accent);font-weight:600}
.article{background:var(--surface);border:1px solid var(--border);border-radius:22px;padding:26px}
.loc{margin:16px 0 22px;padding:11px 14px;border-radius:12px;background:var(--accent-soft);font-size:13px}
.step{display:flex;gap:12px;align-items:flex-start;padding:13px 14px;border-radius:14px;background:var(--soft);margin-bottom:10px}
.step-num{width:24px;height:24px;border-radius:999px;background:var(--accent);color:#fff;font-size:12px;font-weight:700;display:inline-flex;align-items:center;justify-content:center;flex-shrink:0}
.bullets{list-style:none;padding:0;margin:16px 0}
.bullets li{padding:11px 14px;border-radius:12px;background:var(--soft);margin-bottom:8px;font-size:14px}
.privacy{border-left:4px solid var(--green);background:var(--green-bg);color:var(--fg);padding:15px 16px;border-radius:0 14px 14px 0;margin-top:20px;font-size:14px}
.privacy strong{display:block;color:var(--green-fg);font-size:12px;text-transform:uppercase;letter-spacing:.04em;margin-bottom:4px}
.footer{border-top:1px solid var(--border);margin-top:40px;padding:24px 20px;text-align:center;font-size:13px;color:var(--muted)}
.footer a{color:var(--accent);font-weight:600;text-decoration:none}
`

var indexTmpl = template.Must(template.New("help_index").Parse(`<!doctype html>
<html lang="en"{{if .Theme}} data-theme="{{.Theme}}"{{end}}>
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta property="og:site_name" content="Billboard Help Center">
<meta property="og:type" content="website">
<meta property="og:title" content="Billboard Help Center">
<meta property="og:description" content="Guides for 24-hour statuses, private two-way Bells, audience controls, SHA-256 contact sync, and account safety by AlphaCloudes.">
<title>Billboard Help Center</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<header class="topbar"><div class="topbar-inner">
  <a class="brand-row" href="/help"><span class="brand-dot">B</span><span class="brand-name">Billboard Help Center</span></a>
  <div class="nav-links">
    <a class="btn-ghost" href="https://billboard.alphacloudes.com">Main Site</a>
    <a class="btn-primary" href="https://help.billboard.alphacloudes.com">Official Help Hub ↗</a>
  </div>
</div></header>
<section class="hero"><div class="hero-inner">
  <span class="sub-pill">help.billboard.alphacloudes.com</span>
  <h1>How can we help you?</h1>
  <p>Guides for 24-hour statuses, private two-way Bells, audience controls, SHA-256 contact sync, and account safety by AlphaCloudes.</p>
</div></section>
<main class="wrap"><div class="grid">
{{range .Topics}}
  <a class="card" href="/help/{{.Slug}}">
    <span class="tag">{{.Category}} · {{.ReadTime}}</span>
    <h2>{{.Title}}</h2>
    <p>{{.Summary}}</p>
    <span class="more">Read guide ›</span>
  </a>
{{end}}
</div></main>
<footer class="footer">Billboard by AlphaCloudes · <a href="https://billboard.alphacloudes.com">billboard.alphacloudes.com</a> · <a href="https://help.billboard.alphacloudes.com">help.billboard.alphacloudes.com</a></footer>
</body></html>`))

var topicTmpl = template.Must(template.New("help_topic").Funcs(template.FuncMap{
	"inc": func(i int) int { return i + 1 },
}).Parse(`<!doctype html>
<html lang="en"{{if .Theme}} data-theme="{{.Theme}}"{{end}}>
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta property="og:site_name" content="Billboard Help Center">
<meta property="og:type" content="article">
<meta property="og:title" content="{{.Topic.Title}} · Billboard Help Center">
<meta property="og:description" content="{{.Topic.Summary}}">
<title>{{.Topic.Title}} · Billboard Help Center</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<header class="topbar"><div class="topbar-inner">
  <a class="brand-row" href="/help"><span class="brand-dot">B</span><span class="brand-name">Billboard Help Center</span></a>
  <div class="nav-links">
    <a class="btn-ghost" href="https://billboard.alphacloudes.com">Main Website</a>
    <a class="btn-primary" href="https://help.billboard.alphacloudes.com/{{.Topic.Slug}}">Open on help.billboard.alphacloudes.com ↗</a>
  </div>
</div></header>
<main class="wrap"><div class="article-layout">
  <aside class="sidebar">
    <a class="side-link" href="/help">← All Help Topics</a>
    {{range .All}}<a class="side-link {{if eq .Slug $.Topic.Slug}}active{{end}}" href="/help/{{.Slug}}">{{.Title}}</a>{{end}}
  </aside>
  <article class="article">
    <span class="tag">{{.Topic.Category}} · {{.Topic.ReadTime}}</span>
    <h1 style="margin:8px 0 10px;font-size:28px;line-height:1.18">{{.Topic.Title}}</h1>
    <p style="margin:0;color:var(--muted);font-size:15.5px">{{.Topic.Summary}}</p>
    {{if .Topic.InApp}}<div class="loc"><strong style="color:var(--accent)">Where in app:</strong> {{.Topic.InApp}}</div>{{end}}
    {{range $i, $s := .Topic.Steps}}<div class="step"><span class="step-num">{{inc $i}}</span><div><strong>{{$s.Title}}</strong><div style="color:var(--muted);font-size:13.5px;margin-top:2px">{{$s.Detail}}</div></div></div>{{end}}
    <ul class="bullets">{{range .Topic.Bullets}}<li>✓ {{.}}</li>{{end}}</ul>
    <div class="privacy"><strong>Privacy &amp; Control</strong>{{.Topic.Privacy}}</div>
  </article>
</div></main>
<footer class="footer">Billboard by AlphaCloudes · <a href="https://billboard.alphacloudes.com">billboard.alphacloudes.com</a> · <a href="https://help.billboard.alphacloudes.com">help.billboard.alphacloudes.com</a></footer>
</body></html>`))
