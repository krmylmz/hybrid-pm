package httpapi

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/auth"
	"github.com/krmylmz/hybrid-pm/internal/mail"
)

// E-mail texts, in the reader's language (app_user.locale; Turkish unless "en").

// link builds an absolute link into the SPA. The token goes in the URL
// fragment, which browsers never send to servers or in Referer headers.
func (a *api) link(path, token string) string {
	return strings.TrimRight(a.publicURL, "/") + path + "#token=" + url.QueryEscape(token)
}

func (a *api) passwordResetMail(to auth.Recipient, token string) mail.Message {
	if to.Locale == "en" {
		return mail.Message{
			To:      to.Email,
			Subject: "Reset your Hybrid PM password",
			Text: fmt.Sprintf(`Hello %s,

We received a request to reset the password of your Hybrid PM account. Open
the link below to choose a new password. It is valid for %d minutes and can
be used only once.

%s

If you did not ask for this, you can ignore this e-mail; your password does
not change.
`, to.DisplayName, int(auth.PasswordResetTTL/time.Minute), a.link("/reset-password", token)),
		}
	}
	return mail.Message{
		To:      to.Email,
		Subject: "Hybrid PM parola sıfırlama",
		Text: fmt.Sprintf(`Merhaba %s,

Hybrid PM hesabınız için parola sıfırlama isteği aldık. Yeni parola
belirlemek için aşağıdaki bağlantıyı açın. Bağlantı %d dakika geçerlidir ve
yalnızca bir kez kullanılabilir.

%s

Bu isteği siz yapmadıysanız bu e-postayı yok sayabilirsiniz; parolanız
değişmez.
`, to.DisplayName, int(auth.PasswordResetTTL/time.Minute), a.link("/reset-password", token)),
	}
}

func (a *api) inviteMail(u auth.UserAdmin, inviter, tenantName, token string) mail.Message {
	if u.Locale == "en" {
		return mail.Message{
			To:      u.Email,
			Subject: fmt.Sprintf("%s invited you to Hybrid PM", inviter),
			Text: fmt.Sprintf(`Hello %s,

%s invited you to the organization "%s" in Hybrid PM. Open the link below to
accept the invitation and choose your password. It is valid for %d days and
can be used only once.

%s

If you did not expect this invitation, you can ignore this e-mail.
`, u.DisplayName, inviter, tenantName, int(auth.InviteTTL/(24*time.Hour)), a.link("/accept-invite", token)),
		}
	}
	return mail.Message{
		To:      u.Email,
		Subject: fmt.Sprintf("%s sizi Hybrid PM'e davet etti", inviter),
		Text: fmt.Sprintf(`Merhaba %s,

%s sizi Hybrid PM'de "%s" organizasyonuna davet etti. Daveti kabul edip
parolanızı belirlemek için aşağıdaki bağlantıyı açın. Bağlantı %d gün
geçerlidir ve yalnızca bir kez kullanılabilir.

%s

Bu daveti beklemiyorsanız bu e-postayı yok sayabilirsiniz.
`, u.DisplayName, inviter, tenantName, int(auth.InviteTTL/(24*time.Hour)), a.link("/accept-invite", token)),
	}
}

// sendMail delivers in the background so the response time does not tell
// whether an account exists, and a slow mail server does not hold requests.
func (a *api) sendMail(m mail.Message) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := a.mail.Send(ctx, m); err != nil {
			a.log.Error("mail send failed", "err", err, "subject", m.Subject)
		}
	}()
}
