package telbiz

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestNormalisePhone(t *testing.T) {
	for in, want := range map[string]string{
		"+856 20 9876 5432": "2098765432",
		"8562098765432":     "2098765432",
		"02098765432":       "2098765432",
		"2098765432":        "2098765432",
		"+85630 5123456":    "305123456",
	} {
		got, err := NormalisePhone(in)
		if err != nil || got != want {
			t.Errorf("NormalisePhone(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// 0305123456: the 0 is stripped only from 11 digits, as in the Python client.
	for _, in := range []string{"", "1234567890", "209876543210", "abc", "2", "0305123456"} {
		if _, err := NormalisePhone(in); !errors.Is(err, ErrPhone) {
			t.Errorf("NormalisePhone(%q) accepted", in)
		}
	}
}

// fakeTelbiz issues tokens tok1, tok2, … and answers SMS with smsStatus(n, token) for the n-th SMS.
type fakeTelbiz struct {
	mu        sync.Mutex
	tokens    int
	tokenReqs []map[string]string
	sms       []map[string]string
	auths     []string
	smsStatus func(n int, auth string) int
	tokenBody string
}

func (f *fakeTelbiz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body map[string]string
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &body)
	switch r.URL.Path {
	case "/api/v1/connect/token":
		f.tokens++
		f.tokenReqs = append(f.tokenReqs, body)
		if f.tokenBody != "" {
			_, _ = io.WriteString(w, f.tokenBody)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"accessToken": "tok" + strconv.Itoa(f.tokens)})
	case "/api/v1/smsservice/newtransaction":
		f.sms = append(f.sms, body)
		f.auths = append(f.auths, r.Header.Get("Authorization"))
		status := http.StatusOK
		if f.smsStatus != nil {
			status = f.smsStatus(len(f.sms), r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"success":true}`)
	default:
		http.NotFound(w, r)
	}
}

func newFake(t *testing.T, f *fakeTelbiz) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	return New(srv.URL, "client-1", "s3cret", srv.Client())
}

func TestSendSMS(t *testing.T) {
	f := &fakeTelbiz{}
	c := newFake(t, f)
	ctx := context.Background()
	if err := c.SendSMS(ctx, "+856 20 5555 0001", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := c.SendSMS(ctx, "2055550002", "again"); err != nil {
		t.Fatal(err)
	}
	if f.tokens != 1 {
		t.Errorf("token fetched %d times, want once (cached)", f.tokens)
	}
	want := map[string]string{"ClientID": "client-1", "GrantType": "client_credentials", "Scope": "Telbiz_API_SCOPE profile openid", "Secret": "s3cret"}
	if got, _ := json.Marshal(f.tokenReqs[0]); string(got) != mustJSON(want) {
		t.Errorf("token request %s", got)
	}
	if got, _ := json.Marshal(f.sms[0]); string(got) != mustJSON(map[string]string{"Title": "Info", "Message": "hello", "Phone": "2055550001"}) {
		t.Errorf("sms request %s", got)
	}
	if f.auths[0] != "bearer tok1" || f.auths[1] != "bearer tok1" {
		t.Errorf("auth headers %v", f.auths)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestExpiredTokenRetriedOnce(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, 419} {
		f := &fakeTelbiz{smsStatus: func(_ int, auth string) int {
			if auth == "bearer tok1" {
				return status
			}
			return http.StatusOK
		}}
		c := newFake(t, f)
		if err := c.SendSMS(context.Background(), "2055550001", "x"); err != nil {
			t.Fatalf("status %d: %v", status, err)
		}
		if len(f.sms) != 2 || f.auths[1] != "bearer tok2" || f.tokens != 2 {
			t.Errorf("status %d: sms %d auths %v tokens %d", status, len(f.sms), f.auths, f.tokens)
		}
	}
	// Still 401 with a fresh token: one retry only.
	f := &fakeTelbiz{smsStatus: func(int, string) int { return http.StatusUnauthorized }}
	err := newFake(t, f).SendSMS(context.Background(), "2055550001", "x")
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 401 || len(f.sms) != 2 {
		t.Errorf("persistent 401: %v after %d SMS", err, len(f.sms))
	}
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	check := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s: no error", name)
			return
		}
		for _, secret := range []string{"s3cret", "2055550001", "tok1"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: error leaks %q: %v", name, secret, err)
			}
		}
	}
	check("bad phone", newFake(t, &fakeTelbiz{}).SendSMS(ctx, "1234", "x"))
	check("sms 500", newFake(t, &fakeTelbiz{smsStatus: func(int, string) int { return 500 }}).SendSMS(ctx, "2055550001", "x"))
	check("no token", newFake(t, &fakeTelbiz{tokenBody: `{}`}).SendSMS(ctx, "2055550001", "x"))
	check("bad token json", newFake(t, &fakeTelbiz{tokenBody: `nope`}).SendSMS(ctx, "2055550001", "x"))
	alt := &fakeTelbiz{tokenBody: `{"access_token":"tok9"}`}
	if err := newFake(t, alt).SendSMS(ctx, "2055550001", "x"); err != nil || alt.auths[0] != "bearer tok9" {
		t.Errorf("access_token form: %v %v", err, alt.auths)
	}

	tokenDown := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer tokenDown.Close()
	check("token 403", New(tokenDown.URL, "c", "s3cret", tokenDown.Client()).SendSMS(ctx, "2055550001", "x"))

	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	check("transport", New(dead.URL, "c", "s3cret", nil).SendSMS(ctx, "2055550001", "x"))
	check("bad url", New("://bad", "c", "s3cret", nil).SendSMS(ctx, "2055550001", "x"))

	// The default client verifies TLS: a self-signed server is refused.
	srv := httptest.NewTLSServer(&fakeTelbiz{})
	defer srv.Close()
	err := New(srv.URL, "c", "s3cret", nil).SendSMS(ctx, "2055550001", "x")
	if err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("self-signed certificate accepted: %v", err)
	}
	if _, err := New(srv.URL, "c", "s", nil).post(ctx, "x", "/", map[string]any{"f": func() {}}, "", nil); err == nil {
		t.Error("unmarshalable body accepted")
	}
}
