package email

import (
	"fmt"
	"html"
	"time"
)

func BuildLoginAlertEmail(
	recipientEmail, displayName, methodLabel, deviceName, ipAddress string,
	signedInAt time.Time,
) EmailMessage {
	safeName := html.EscapeString(displayName)
	if safeName == "" {
		safeName = "there"
	}
	safeMethod := html.EscapeString(methodLabel)
	safeDevice := html.EscapeString(deviceName)
	if safeDevice == "" {
		safeDevice = "Android device"
	}
	safeIP := html.EscapeString(ipAddress)
	if safeIP == "" {
		safeIP = "Unavailable"
	}
	whenText := signedInAt.UTC().Format("Jan 2, 2006 at 15:04 UTC")

	body := fmt.Sprintf(`
      <p style="margin:0 0 8px 0; font-size:12px; font-weight:700; letter-spacing:0.08em; text-transform:uppercase; color:#1877F2;">Security Alert</p>
      <h1 class="bb-title" style="margin:0 0 12px 0; font-size:24px; line-height:30px; font-weight:800; letter-spacing:-0.025em; color:#111B21;">New sign-in to your Billboard account</h1>
      <p class="bb-text" style="margin:0 0 20px 0; font-size:15px; line-height:24px; color:#4A5568;">
        Hi %s, we noticed a new sign-in to your account. If this was you, you don&rsquo;t need to do anything.
      </p>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="bb-panel" style="background-color:#F0F6FF; border-radius:16px; margin:0 0 20px 0;">
        <tr>
          <td style="padding:18px 20px; font-size:14px; line-height:24px; color:#111B21;">
            <strong>Method:</strong> %s<br/>
            <strong>Device:</strong> %s<br/>
            <strong>IP Address:</strong> %s<br/>
            <strong>Time:</strong> %s
          </td>
        </tr>
      </table>

      <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="border-top:1px solid #EDF2F7; margin:4px 0 0 0;" class="bb-divider">
        <tr>
          <td class="bb-muted" style="padding-top:14px; font-size:13px; line-height:20px; color:#6B7A8C;">
            <strong>Didn&rsquo;t recognize this sign-in?</strong> Open Billboard &rarr; Settings &rarr; Account &amp; Security &rarr; Active Sessions to log out unfamiliar devices immediately. You can turn off login alerts anytime in Account &amp; Security.
          </td>
        </tr>
      </table>
    `, safeName, safeMethod, safeDevice, safeIP, html.EscapeString(whenText))

	return EmailMessage{
		To:      recipientEmail,
		Subject: "Security alert: New sign-in to your Billboard account",
		Tag:     "login_alert",
		HTML: renderBillboardShell(
			fmt.Sprintf("New sign-in via %s on %s.", methodLabel, deviceName),
			RecoverBannerURL,
			"Billboard Security Alert",
			recipientEmail,
			body,
		),
		Text: fmt.Sprintf(
			"Hi %s,\n\nNew sign-in to your Billboard account:\n- Method: %s\n- Device: %s\n- IP: %s\n- Time: %s\n\nIf this wasn't you, open Billboard -> Settings -> Account & Security -> Active Sessions to sign out unfamiliar devices.\n\n— Billboard by AlphaCloudes",
			displayName, methodLabel, deviceName, ipAddress, whenText,
		),
	}
}
