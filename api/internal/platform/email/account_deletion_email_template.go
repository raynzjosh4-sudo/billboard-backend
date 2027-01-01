package email

import (
	"fmt"
	"html"
)

func BuildAccountDeletionCodeEmail(recipientEmail, username, code string, expiresMinutes int) EmailMessage {
	safeCode := html.EscapeString(code)
	safeHandle := html.EscapeString("@" + username)
	if username == "" {
		safeHandle = "your Billboard account"
	}

	body := fmt.Sprintf(`
      <p style="margin:0 0 8px 0; font-size:12px; font-weight:700; letter-spacing:0.08em; text-transform:uppercase; color:#DC2626;">Account Deletion Verification</p>
      <h1 class="bb-title" style="margin:0 0 12px 0; font-size:26px; line-height:32px; font-weight:800; letter-spacing:-0.025em; color:#111B21;">Confirm permanent deletion</h1>
      <p class="bb-text" style="margin:0 0 22px 0; font-size:15px; line-height:24px; color:#4A5568;">
        We received a request on <strong>billboard.alphacloudes.com</strong> to permanently delete <strong>%s</strong>. Enter this 6-digit confirmation code to complete deletion. It expires in <strong>%d minutes</strong>.
      </p>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="bb-panel" style="background-color:#FEF2F2; border-radius:16px; margin:0 0 22px 0;">
        <tr>
          <td align="center" style="padding:24px 16px;">
            <span class="bb-otp" style="font-family:'SFMono-Regular', Consolas, 'Liberation Mono', Menlo, monospace; font-size:38px; font-weight:800; letter-spacing:10px; color:#111B21; padding-left:10px;">%s</span>
          </td>
        </tr>
      </table>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="border-top:1px solid #EDF2F7; margin:4px 0 0 0;" class="bb-divider">
        <tr>
          <td class="bb-muted" style="padding-top:16px; font-size:13px; line-height:20px; color:#6B7A8C;">
            <strong>Did not request this?</strong> Ignore this email and your account will remain untouched and secure.
          </td>
        </tr>
      </table>
    `, safeHandle, expiresMinutes, safeCode)

	return EmailMessage{
		To:      recipientEmail,
		Subject: fmt.Sprintf("%s — Confirm Billboard account deletion", code),
		Tag:     "account_deletion_code",
		HTML: renderBillboardShell(
			fmt.Sprintf("Your Billboard account deletion code is %s. Expires in %d minutes.", code, expiresMinutes),
			RecoverBannerURL,
			"Billboard account deletion verification",
			recipientEmail,
			body,
		),
		Text: fmt.Sprintf(
			"Your Billboard account deletion code for %s is: %s\n\nThis code expires in %d minutes. If you did not request account deletion, ignore this email.\n\n— Billboard by AlphaCloudes",
			safeHandle, code, expiresMinutes,
		),
	}
}

func BuildAccountDeletionConfirmedEmail(recipientEmail, username, referenceCode string) EmailMessage {
	safeHandle := html.EscapeString("@" + username)
	safeRef := html.EscapeString(referenceCode)

	body := fmt.Sprintf(`
      <p style="margin:0 0 8px 0; font-size:12px; font-weight:700; letter-spacing:0.08em; text-transform:uppercase; color:#1877F2;">Account Removed</p>
      <h1 class="bb-title" style="margin:0 0 12px 0; font-size:26px; line-height:32px; font-weight:800; letter-spacing:-0.025em; color:#111B21;">Your Billboard account has been deleted</h1>
      <p class="bb-text" style="margin:0 0 18px 0; font-size:15px; line-height:24px; color:#4A5568;">
        Your profile (<strong>%s</strong>), linked sign-in identifiers, active device sessions, statuses, Bells, follower connections, and synced contact hashes have been permanently deleted.
      </p>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="bb-panel" style="background-color:#F0F6FF; border-radius:16px; margin:0 0 20px 0;">
        <tr>
          <td style="padding:18px 20px; font-size:14px; line-height:22px; color:#111B21;">
            <strong>Deletion Reference:</strong> %s<br />
            <span style="color:#4A5568;">Encrypted backups and security audit records expire automatically within 30 days.</span>
          </td>
        </tr>
      </table>
    `, safeHandle, safeRef)

	return EmailMessage{
		To:      recipientEmail,
		Subject: fmt.Sprintf("Billboard account deleted (%s)", referenceCode),
		Tag:     "account_deletion_confirmed",
		HTML: renderBillboardShell(
			fmt.Sprintf("Your Billboard account has been deleted (Reference %s).", referenceCode),
			RecoverBannerURL,
			"Billboard account deleted",
			recipientEmail,
			body,
		),
		Text: fmt.Sprintf(
			"Your Billboard account (%s) has been permanently deleted.\n\nReference: %s\nEncrypted backups expire within 30 days.\n\n— Billboard by AlphaCloudes",
			safeHandle, referenceCode,
		),
	}
}

func BuildAccountDeletionRequestReceivedEmail(recipientEmail, identifier, referenceCode string) EmailMessage {
	safeIdentifier := html.EscapeString(identifier)
	safeRef := html.EscapeString(referenceCode)

	body := fmt.Sprintf(`
      <p style="margin:0 0 8px 0; font-size:12px; font-weight:700; letter-spacing:0.08em; text-transform:uppercase; color:#1877F2;">Deletion Request Received</p>
      <h1 class="bb-title" style="margin:0 0 12px 0; font-size:26px; line-height:32px; font-weight:800; letter-spacing:-0.025em; color:#111B21;">We logged your deletion request</h1>
      <p class="bb-text" style="margin:0 0 18px 0; font-size:15px; line-height:24px; color:#4A5568;">
        We received a data &amp; account deletion request for <strong>%s</strong>. Because this submission did not verify an in-account email OTP, our privacy team will verify ownership with you before processing removal.
      </p>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="bb-panel" style="background-color:#F0F6FF; border-radius:16px; margin:0 0 20px 0;">
        <tr>
          <td style="padding:18px 20px; font-size:14px; line-height:22px; color:#111B21;">
            <strong>Ticket Reference:</strong> %s<br />
            <span style="color:#4A5568;">Questions? Reply or contact privacy@alphacloudes.com with this reference.</span>
          </td>
        </tr>
      </table>
    `, safeIdentifier, safeRef)

	return EmailMessage{
		To:      recipientEmail,
		Subject: fmt.Sprintf("Billboard deletion request received (%s)", referenceCode),
		Tag:     "account_deletion_request",
		HTML: renderBillboardShell(
			fmt.Sprintf("Your Billboard deletion request (%s) has been received.", referenceCode),
			RecoverBannerURL,
			"Billboard deletion request received",
			recipientEmail,
			body,
		),
		Text: fmt.Sprintf(
			"We received your Billboard account deletion request for %s.\n\nReference: %s\nOur privacy team will follow up to verify ownership if needed. Contact privacy@alphacloudes.com.\n\n— Billboard by AlphaCloudes",
			identifier, referenceCode,
		),
	}
}
