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

// E-mail texts. Turkish only for now (all users default to locale "tr");
// per-locale templates come with i18n.

// link builds an absolute link into the SPA. The token goes in the URL
// fragment, which browsers never send to servers or in Referer headers.
func (a *api) link(path, token string) string {
	return strings.TrimRight(a.publicURL, "/") + path + "#token=" + url.QueryEscape(token)
}

func (a *api) passwordResetMail(to auth.Recipient, token string) mail.Message {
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
