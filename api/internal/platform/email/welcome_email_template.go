package email

import (
	"fmt"
	"html"
)

func BuildWelcomeEmail(recipientEmail, displayName string) EmailMessage {
	name := displayName
	if name == "" {
		name = "there"
	}
	safeName := html.EscapeString(name)

	body := fmt.Sprintf(`
      <p style="margin:0 0 8px 0; font-size:12px; font-weight:700; letter-spacing:0.08em; text-transform:uppercase; color:#1877F2;">Welcome to Billboard</p>
      <h1 class="bb-title" style="margin:0 0 12px 0; font-size:26px; line-height:32px; font-weight:800; letter-spacing:-0.025em; color:#111B21;">You&rsquo;re in, %s.</h1>
      <p class="bb-text" style="margin:0 0 24px 0; font-size:15px; line-height:24px; color:#4A5568;">
        Your space for 24-hour moments, expressive statuses, and live Bells is ready. Share what&rsquo;s happening right now&mdash;it stays fresh and disappears when the moment passes.
      </p>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="bb-panel" style="background-color:#F4F8FE; border-radius:14px; margin:0 0 24px 0;">
        <tr>
          <td style="padding:18px 20px;">
            <p class="bb-title" style="margin:0 0 6px 0; font-size:14px; font-weight:700; color:#111B21;">Three things to try first</p>
            <p class="bb-text" style="margin:0 0 8px 0; font-size:14px; line-height:21px; color:#4A5568;"><strong>1. Post a status</strong> &mdash; Photos, video, voice notes, text, collages, or polls with music and stickers.</p>
            <p class="bb-text" style="margin:0 0 8px 0; font-size:14px; line-height:21px; color:#4A5568;"><strong>2. Ring a Bell</strong> &mdash; Connect straight on WhatsApp, calls, or socials without awkward DMs.</p>
            <p class="bb-text" style="margin:0; font-size:14px; line-height:21px; color:#4A5568;"><strong>3. Choose your audience</strong> &mdash; Share publicly, with followers, or just your close circle.</p>
          </td>
        </tr>
      </table>

      <table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin:0 0 18px 0;">
        <tr>
          <td align="center" style="border-radius:999px; background-color:#1877F2;">
            <a href="https://billboard.alphacloudes.com" style="display:inline-block; padding:14px 28px; font-size:15px; font-weight:700; color:#FFFFFF; text-decoration:none; border-radius:999px;">Explore Billboard</a>
          </td>
        </tr>
      </table>

      <p class="bb-muted" style="margin:0; font-size:12.5px; line-height:19px; color:#6B7A8C;">
        If you didn&rsquo;t create this account, you can safely ignore this email or remove it from the app at any time.
      </p>
    `, safeName)

	return EmailMessage{
		To:      recipientEmail,
		Subject: "Welcome to Billboard — you're all set",
		Tag:     "welcome",
		HTML: renderBillboardShell(
			"Welcome to Billboard! Post 24-hour statuses and connect with Bells.",
			WelcomeBannerURL,
			"Welcome to Billboard",
			recipientEmail,
			body,
		),
		Text: fmt.Sprintf(
			"Welcome to Billboard, %s!\n\nYour account is ready. Post 24-hour statuses, share voice notes and polls, and connect through live Bells.\n\nVisit https://billboard.alphacloudes.com — if you didn't create this account, you can safely ignore this email.\n\n— Billboard by AlphaCloudes",
			name,
		),
	}
}
