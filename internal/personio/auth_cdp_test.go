package personio

import (
	"testing"

	"github.com/chromedp/cdproto/network"
)

func TestSessionFromCookies(t *testing.T) {
	t.Parallel()

	session := &network.Cookie{Name: "ATHENA_SESSION", Value: "s", Domain: "example.app.personio.com"}
	xsrf := &network.Cookie{Name: "XSRF-TOKEN", Value: "t%3D", Domain: "example.app.personio.com"}
	foreign := &network.Cookie{Name: "idp", Value: "x", Domain: "idp.example.org"}

	for _, tc := range []struct {
		name        string
		cookies     []*network.Cookie
		wantCookies int
		wantXSRF    string
		wantErr     bool
	}{
		{
			name:        "session and XSRF cookie",
			cookies:     []*network.Cookie{session, xsrf},
			wantCookies: 2,
			wantXSRF:    "t=",
		},
		{
			// Regression: Personio dropped the XSRF cookie in December 2026
			// and every login was rejected although it had succeeded.
			name:        "no XSRF cookie is accepted",
			cookies:     []*network.Cookie{session},
			wantCookies: 1,
		},
		{
			name:        "foreign cookies are dropped",
			cookies:     []*network.Cookie{session, foreign},
			wantCookies: 1,
		},
		{
			name:    "only foreign cookies",
			cookies: []*network.Cookie{foreign},
			wantErr: true,
		},
		{
			name:    "no cookies at all",
			wantErr: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sess, err := sessionFromCookies("example", "example.app.personio.com", tc.cookies)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got session with %d cookies", len(sess.Cookies))
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(sess.Cookies) != tc.wantCookies {
				t.Errorf("cookies=%d want %d", len(sess.Cookies), tc.wantCookies)
			}
			if got := sess.XSRFToken(); got != tc.wantXSRF {
				t.Errorf("XSRFToken()=%q want %q", got, tc.wantXSRF)
			}
			if sess.Tenant != "example" || sess.AppHost != "example.app.personio.com" {
				t.Errorf("tenant/host = %q/%q", sess.Tenant, sess.AppHost)
			}
			if sess.Expired() {
				t.Error("fresh session reports Expired()")
			}
		})
	}
}
