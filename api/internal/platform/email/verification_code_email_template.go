package email

import (
	"fmt"
	"html"
)

func BuildVerificationCodeEmail(recipientEmail, code string, expiresMinutes int) EmailMessage {
	safeCode := html.EscapeString(code)

	body := fmt.Sprintf(`
      <p style="margin:0 0 8px 0; font-size:12px; font-weight:700; letter-spacing:0.08em; text-transform:uppercase; color:#1877F2;">Verification Code</p>
      <h1 class="bb-title" style="margin:0 0 12px 0; font-size:26px; line-height:32px; font-weight:800; letter-spacing:-0.025em; color:#111B21;">Confirm your email</h1>
      <p class="bb-text" style="margin:0 0 22px 0; font-size:15px; line-height:24px; color:#4A5568;">
        Enter this 6-digit code in Billboard to finish signing in. It expires in <strong>%d minutes</strong>.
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
            <strong>Keep this code private.</strong> Billboard will never call or message you asking for this code. If you didn&rsquo;t request it, simply ignore this email&mdash;your account stays safe.
          </td>
        </tr>
      </table>
    `, expiresMinutes, safeCode)

	return EmailMessage{
		To:      recipientEmail,
		Subject: fmt.Sprintf("%s is your Billboard verification code", code),
		Tag:     "otp_login",
		HTML: renderBillboardShell(
			fmt.Sprintf("Your Billboard code is %s. Expires in %d minutes.", code, expiresMinutes),
			CodeBannerURL,
			"Your Billboard verification code",
			recipientEmail,
			body,
		),
		Text: fmt.Sprintf(
			"Your Billboard verification code is: %s\n\nThis code expires in %d minutes. Keep it private—Billboard will never ask you for it.\n\nIf you didn't request this code, you can safely ignore this email.\n\n— Billboard by AlphaCloudes",
			code, expiresMinutes,
		),
	}
}
