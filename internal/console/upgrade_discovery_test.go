package console

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type releaseRoundTrip func(*http.Request) (*http.Response, error)

func (f releaseRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLatestRelease(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"stable", `{"tag_name":"v1.2.3","draft":false,"prerelease":false}`, "v1.2.3", 200},
		{"prerelease", `{"tag_name":"v1.2.3","draft":false,"prerelease":true}`, "", 200},
		{"draft", `{"tag_name":"v1.2.3","draft":true,"prerelease":false}`, "", 200},
		{"missing flags", `{"tag_name":"v1.2.3"}`, "", 200},
		{"null flags", `{"tag_name":"v1.2.3","draft":null,"prerelease":false}`, "", 200},
		{"invalid tag", `{"tag_name":"v1.2.3/../../x","draft":false,"prerelease":false}`, "", 200},
		{"leading zero", `{"tag_name":"v01.2.3","draft":false,"prerelease":false}`, "", 200},
		{"oversize", strings.Repeat(" ", 65537), "", 200},
		{"redirect", ``, "", 302},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: releaseRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != latestReleaseURL || r.Method != "GET" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			got, err := latestRelease(context.Background(), client)
			if tc.want == "" && err == nil || tc.want != "" && (err != nil || got != tc.want) {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func TestReleaseDiscoveryDoesNotFollowRedirect(t *testing.T) {
	client := discoveryClient()
	calls := 0
	client.Transport = releaseRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		h := make(http.Header)
		h.Set("Location", "https://example.invalid/redirected")
		return &http.Response{StatusCode: http.StatusFound, Header: h, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	if _, err := latestRelease(context.Background(), client); err == nil || calls != 1 {
		t.Fatalf("redirect: calls=%d err=%v", calls, err)
	}
}

func TestReleaseDiscoveryRequiresOwnerSession(t *testing.T) {
	s := archiveServer(t)
	mux := http.NewServeMux()
	s.routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/desk/release", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", w.Code)
	}
}

func TestUpgradeActionRequiresOwnerAndOriginAndFailsClosed(t *testing.T) {
	s := archiveServer(t)
	s.origin = "https://inbox.example"
	if _, err := s.db.Exec("INSERT INTO sessions VALUES(?,?,NULL)", hash("owner-session"), now()+60000); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s.routes(mux)
	for _, tc := range []struct {
		name, origin string
		owner        bool
		want         int
	}{
		{"missing origin", "", true, 403}, {"wrong origin", "https://other.example", true, 403},
		{"no owner", s.origin, false, 401}, {"owner", s.origin, true, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/desk/upgrade", strings.NewReader(`{"version":"v1.2.3"}`))
			r.Header.Set("Origin", tc.origin)
			if tc.owner {
				r.AddCookie(&http.Cookie{Name: "oai_session", Value: "owner-session"})
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}
