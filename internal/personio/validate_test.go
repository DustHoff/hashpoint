package personio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeSession returns a Session with a single XSRF cookie so XSRFToken()
// finds something to send. Domain is left empty so the jar attaches the
// cookie against whatever host the test server runs on.
func fakeSession() *Session {
	return &Session{
		Tenant:     "lmis",
		AppHost:    "lmis.app.personio.com",
		CapturedAt: time.Now().UTC(),
		Cookies: []SessionCookie{
			{Name: "XSRF-TOKEN", Value: "deadbeef", Path: "/"},
			{Name: "PERSONIO_SESSION", Value: "session-value", Path: "/"},
		},
	}
}

func TestValidateAt_Success200(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/navigation/context" {
			t.Errorf("unexpected probe path %q", r.URL.Path)
		}
		if got := r.Header.Get("x-athena-xsrf-token"); got != "deadbeef" {
			t.Errorf("missing XSRF header: got %q", got)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true,"data":{}}`))
	}))
	defer srv.Close()

	if err := validateAt(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, fakeSession()); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
}

// Personio no longer issues an XSRF cookie. Such a session must validate, and
// the header must be absent rather than sent empty.
func TestValidateAt_WithoutXSRFCookie(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, ok := r.Header[http.CanonicalHeaderKey("x-athena-xsrf-token")]; ok {
			t.Errorf("unexpected XSRF header: %q", got)
		}
		if c, err := r.Cookie("PERSONIO_SESSION"); err != nil || c.Value != "session-value" {
			t.Errorf("session cookie not replayed: %v, %v", c, err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sess := fakeSession()
	sess.Cookies = sess.Cookies[1:] // drop XSRF-TOKEN
	if err := validateAt(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, sess); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
}

func TestValidateAt_401IsExpired(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	err := validateAt(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, fakeSession())
	if err == nil {
		t.Fatal("expected error for 401")
	}
	if !strings.Contains(err.Error(), "unauthenticated") {
		t.Errorf("expected unauthenticated error, got %v", err)
	}
	if !errors.Is(err, ErrSessionExpired) {
		t.Errorf("expected errors.Is(err, ErrSessionExpired); got %v", err)
	}
}

func TestValidateAt_403IsExpired(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	err := validateAt(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, fakeSession())
	if err == nil {
		t.Fatal("expected error for 403")
	}
	if !errors.Is(err, ErrSessionExpired) {
		t.Errorf("expected errors.Is(err, ErrSessionExpired); got %v", err)
	}
}

func TestValidateAt_LoginRedirectIsExpired(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/login/index")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	err := validateAt(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, fakeSession())
	if err == nil {
		t.Fatal("expected error for /login redirect")
	}
	if !strings.Contains(err.Error(), "/login") {
		t.Errorf("expected /login marker in error, got %v", err)
	}
	if !errors.Is(err, ErrSessionExpired) {
		t.Errorf("expected errors.Is(err, ErrSessionExpired); got %v", err)
	}
}

func TestValidateAt_AuthRedirectIsExpired(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/auth/sign-in")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	err := validateAt(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, fakeSession())
	if err == nil {
		t.Fatal("expected error for /auth redirect")
	}
	if !errors.Is(err, ErrSessionExpired) {
		t.Errorf("expected errors.Is(err, ErrSessionExpired); got %v", err)
	}
}

// Personio's app shell used to return a non-/login redirect (e.g. to the
// app subdomain) for half-valid cookies; the bug was that the old Validate
// treated this as success. The probe now hits the API and any redirect is
// treated as failure.
func TestValidateAt_OtherRedirectFailsClosed(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "https://lmis.app.personio.com/dashboard")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	err := validateAt(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, fakeSession())
	if err == nil {
		t.Fatal("expected error for non-/login redirect")
	}
	if !strings.Contains(err.Error(), "unexpected redirect") {
		t.Errorf("expected unexpected-redirect error, got %v", err)
	}
	// A non-/login redirect is a fail-closed signal but NOT a session
	// expiry — the App layer must not purge the stored session on it.
	if errors.Is(err, ErrSessionExpired) {
		t.Errorf("non-/login redirect should not surface as ErrSessionExpired; got %v", err)
	}
}

func TestValidateAt_5xxIsError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	err := validateAt(context.Background(), &http.Client{Timeout: 5 * time.Second}, srv.URL, fakeSession())
	if err == nil {
		t.Fatal("expected error for 502")
	}
	if !strings.Contains(err.Error(), "unexpected status") {
		t.Errorf("expected unexpected-status error, got %v", err)
	}
	// A 5xx is a server-side issue, not a cookie problem — must NOT
	// trigger the App-layer session purge.
	if errors.Is(err, ErrSessionExpired) {
		t.Errorf("5xx should not surface as ErrSessionExpired; got %v", err)
	}
}

func TestValidate_NilSession(t *testing.T) {
	t.Parallel()
	err := Validate(context.Background(), nil)
	if !errors.Is(err, ErrNoSession) {
		t.Fatalf("expected ErrNoSession, got %v", err)
	}
}

func TestValidate_NoHostNoTenant(t *testing.T) {
	t.Parallel()
	err := Validate(context.Background(), &Session{})
	if err == nil || !strings.Contains(err.Error(), "no host") {
		t.Fatalf("expected no-host error, got %v", err)
	}
}
