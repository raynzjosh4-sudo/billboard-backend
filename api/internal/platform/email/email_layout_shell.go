package email

import (
	"fmt"
	"html"
)

// renderBillboardShell wraps every transactional email in a clean, table-based,
// dark-mode-friendly layout designed for Gmail, Apple Mail, and Outlook.
func renderBillboardShell(
	preheader string,
	bannerURL string,
	bannerAlt string,
	recipientEmail string,
	bodyHTML string,
) string {
	safePreheader := html.EscapeString(preheader)
	safeBanner := html.EscapeString(bannerURL)
	safeAlt := html.EscapeString(bannerAlt)
	safeRecipient := html.EscapeString(recipientEmail)

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en" xmlns="http://www.w3.org/1999/xhtml">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <meta name="color-scheme" content="light dark" />
  <meta name="supported-color-schemes" content="light dark" />
  <title>Billboard</title>
  <style>
    body, table, td { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif; }
    img { border: 0; outline: none; text-decoration: none; display: block; max-width: 100%%; }
    @media only screen and (max-width: 560px) {
      .bb-shell { padding: 20px 12px !important; }
      .bb-body { padding: 24px 20px 28px 20px !important; }
      .bb-title { font-size: 23px !important; }
      .bb-otp { font-size: 32px !important; letter-spacing: 8px !important; }
    }
    @media (prefers-color-scheme: dark) {
      .bb-canvas { background-color: #0B141A !important; }
      .bb-card { background-color: #111B21 !important; }
      .bb-title { color: #F5F7FA !important; }
      .bb-text { color: #BAC7D5 !important; }
      .bb-muted { color: #8696A0 !important; }
      .bb-panel { background-color: #182229 !important; }
      .bb-otp { color: #FFFFFF !important; }
      .bb-divider { border-top-color: #222E35 !important; }
    }
  </style>
</head>
<body class="bb-canvas" style="margin:0; padding:0; background-color:#F2F5F8; -webkit-font-smoothing:antialiased;">
  <!-- Hidden inbox preview text -->
  <div style="display:none; max-height:0; overflow:hidden; opacity:0; mso-hide:all;">%s&#847;&zwnj;&nbsp;&#847;&zwnj;&nbsp;&#847;&zwnj;&nbsp;</div>

  <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="bb-canvas" style="background-color:#F2F5F8;">
    <tr>
      <td align="center" class="bb-shell" style="padding:36px 16px;">
        <!-- Brand mark above card -->
        <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="max-width:520px;">
          <tr>
            <td style="padding:0 4px 16px 4px;">
              <span style="display:inline-block; width:10px; height:10px; border-radius:999px; background-color:#1877F2; vertical-align:middle; margin-right:8px;"></span>
              <span style="font-size:17px; font-weight:800; letter-spacing:-0.02em; color:#1877F2; vertical-align:middle;">Billboard</span>
            </td>
          </tr>
        </table>

        <!-- Main Card -->
        <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="bb-card" style="max-width:520px; background-color:#FFFFFF; border-radius:20px; overflow:hidden; box-shadow:0 8px 30px rgba(17,27,33,0.06);">
          <tr>
            <td style="padding:0; background-color:#E6F1FF;">
              <img src="%s" alt="%s" width="520" style="width:100%%; max-width:520px; height:auto; display:block;" />
            </td>
          </tr>
          <tr>
            <td class="bb-body" style="padding:30px 32px 34px 32px;">
              %s
            </td>
          </tr>
        </table>

        <!-- Minimal Footer -->
        <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="max-width:520px;">
          <tr>
            <td class="bb-muted" style="padding:20px 8px 0 8px; text-align:center; font-size:12px; line-height:18px; color:#6B7A8C;">
              Sent to <span style="color:#4F5E6F; font-weight:600;">%s</span><br />
              Billboard by Microbond &middot; Share your moment, stay real.
            </td>
          </tr>
        </table>
      </td>
    </tr>
  </table>
</body>
</html>`, safePreheader, safeBanner, safeAlt, bodyHTML, safeRecipient)
}
