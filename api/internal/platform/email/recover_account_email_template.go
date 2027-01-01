package email

import (
	"fmt"
	"html"
)

func BuildRecoverAccountEmail(recipientEmail, code string, expiresMinutes int) EmailMessage {
	safeCode := html.EscapeString(code)

	body := fmt.Sprintf(`
      <p style="margin:0 0 8px 0; font-size:12px; font-weight:700; letter-spacing:0.08em; text-transform:uppercase; color:#1877F2;">Account Recovery</p>
      <h1 class="bb-title" style="margin:0 0 12px 0; font-size:26px; line-height:32px; font-weight:800; letter-spacing:-0.025em; color:#111B21;">Get back into Billboard</h1>
      <p class="bb-text" style="margin:0 0 22px 0; font-size:15px; line-height:24px; color:#4A5568;">
        We received a request to recover your Billboard account. Use this one-time code to verify it&rsquo;s really you. It expires in <strong>%d minutes</strong>.
      </p>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="bb-panel" style="background-color:#F0F6FF; border-radius:16px; margin:0 0 22px 0;">
        <tr>
          <td align="center" style="padding:24px 16px;">
            <span class="bb-otp" style="font-family:'SFMono-Regular', Consolas, 'Liberation Mono', Menlo, monospace; font-size:38px; font-weight:800; letter-spacing:10px; color:#111B21; padding-left:10px;">%s</span>
          </td>
        </tr>
      </table>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="border-top:1px solid #EDF2F7; margin:4px 0 0 0;" class="bb-divider">
        <tr>
          <td class="bb-muted" style="padding-top:16px; font-size:13px; line-height:20px; color:#6B7A8C;">
            <strong>Didn&rsquo;t request account recovery?</strong> No action is needed. Without this code, nobody can access your account or change your details.
          </td>
        </tr>
      </table>
    `, expiresMinutes, safeCode)

	return EmailMessage{
		To:      recipientEmail,
		Subject: fmt.Sprintf("%s is your Billboard recovery code", code),
		Tag:     "otp_recovery",
		HTML: renderBillboardShell(
			fmt.Sprintf("Your Billboard recovery code is %s. Expires in %d minutes.", code, expiresMinutes),
			RecoverBannerURL,
			"Recover your Billboard account",
			recipientEmail,
			body,
		),
		Text: fmt.Sprintf(
			"We received a request to recover your Billboard account.\n\nYour recovery code is: %s\n\nThis code expires in %d minutes. If you didn't request this, ignore this email—your account remains safe.\n\n— Billboard by AlphaCloudes",
			code, expiresMinutes,
		),
	}
}
