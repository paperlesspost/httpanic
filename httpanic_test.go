package httpanic

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	pageID       = "page-123"
	pageJSON     = `{"id": "` + pageID + `"}`
	pageEnvelope = `{"data":` + pageJSON + `}`
)

type page struct {
	ID string
}

// newServer echoes request details back in headers and serves a few fixed routes.
func newServer(t *testing.T) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Method", r.Method)
		w.Header().Set("X-Authorization", r.Header.Get("Authorization"))
		w.Header().Set("X-Content-Type", r.Header.Get("Content-Type"))
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Body", string(body))

		switch {
		case r.URL.Path == "/ready":
			if r.Method == http.MethodHead || r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case r.URL.Path == "/pages/"+pageID:
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
			}
			_, _ = io.WriteString(w, pageEnvelope)
		case r.URL.Path == "/not-a-page":
			w.WriteHeader(http.StatusTeapot)
			_, _ = io.WriteString(w, `{"data": "not a page"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func assertPanics(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("expected panic")
		}
	}()
	fn()
}

func assertEqual[T comparable](t *testing.T, want, got T) {
	t.Helper()
	if want != got {
		t.Errorf("want %v, got %v", want, got)
	}
}

func assertJSONEq(t *testing.T, want, got string) {
	t.Helper()
	var w, g any
	Unmarshal([]byte(want), &w)
	Unmarshal([]byte(got), &g)
	if string(Marshal(w)) != string(Marshal(g)) {
		t.Errorf("want %s, got %s", want, got)
	}
}

func fakeToken(user string, roles ...string) (string, error) {
	return user + ":" + strings.Join(roles, ","), nil
}

func TestNew(t *testing.T) {
	t.Parallel()

	client := New()
	if client.headers == nil {
		t.Fatal("headers not initialized")
	}
	assertEqual(t, "application/json", client.contentType)
	assertEqual(t, http.DefaultClient, client.httpClient)
}

func TestAsUser(t *testing.T) {
	t.Parallel()

	client := New().WithTokenFunc(fakeToken).AsUser("42", "editor", "viewer")
	assertEqual(t, "Bearer 42:editor,viewer", client.headers.Get("Authorization"))
	assertEqual(t, "42:editor,viewer", client.BearerToken())

	assertPanics(t, func() { New().AsUser("42") })
	assertPanics(t, func() {
		New().WithTokenFunc(func(string, ...string) (string, error) {
			return "", errors.New("boom")
		}).AsUser("42")
	})
}

func TestAsAdmin(t *testing.T) {
	t.Parallel()

	client := New().WithTokenFunc(fakeToken).AsAdmin("1")
	assertEqual(t, "Bearer 1:admin", client.headers.Get("Authorization"))

	client = New().WithTokenFunc(fakeToken).WithAdminRoles("root", "staff").AsAdmin("1")
	assertEqual(t, "Bearer 1:root,staff", client.headers.Get("Authorization"))
}

func TestAsAnonymous(t *testing.T) {
	t.Parallel()

	client := New().WithBearerToken("clear-me-out").AsAnonymous()
	assertEqual(t, "", client.headers.Get("Authorization"))
	assertEqual(t, "", client.BearerToken())

	client = New().AsAnonymous()
	assertEqual(t, "", client.headers.Get("Authorization"))
}

func TestWithHeader(t *testing.T) {
	t.Parallel()

	client := New().
		WithBearerToken("tok").
		WithHeader(http.Header{"X-Test": []string{"test"}})
	assertEqual(t, "test", client.headers.Get("X-Test"))
	assertEqual(t, "Bearer tok", client.headers.Get("Authorization"))

	// non-canonical keys are canonicalized so Get/Del still find them
	client = New().WithHeader(http.Header{"authorization": []string{"Bearer raw"}})
	assertEqual(t, "raw", client.BearerToken())
	client.AsAnonymous()
	assertEqual(t, 0, len(client.headers))
}

func TestWithBaseURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		baseURL string
		want    string
	}{
		{"scheme", "http://example.com", "http://example.com"},
		{"no scheme", "example.com", "http://example.com"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := New().WithBaseURL(test.baseURL)
			assertEqual(t, test.want, client.baseURL)
		})
	}
}

func TestWithHTTPClient(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	var called bool
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		return http.DefaultTransport.RoundTrip(r)
	})}

	resp := New().WithBaseURL(srv.URL).WithHTTPClient(hc).Get("/ready")
	assertEqual(t, http.StatusOK, resp.StatusCode)
	assertEqual(t, true, called)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWithReturnValue(t *testing.T) {
	t.Parallel()

	type user struct {
		Name  string
		Email string
	}
	client := New().WithReturnValue(new(user))
	if _, ok := client.returnValue.(*user); !ok {
		t.Errorf("returnValue is %T", client.returnValue)
	}

	assertPanics(t, func() { New().WithReturnValue(user{}) })
	assertPanics(t, func() { New().WithReturnValueRaw(user{}) })
}

func TestWithReturnBytes(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	var returnBytes []byte
	resp := New().
		WithBaseURL(srv.URL).
		WithReturnBytes(&returnBytes).
		Get("/ready")

	assertEqual(t, http.StatusOK, resp.StatusCode)
	assertJSONEq(t, `{"status":"ok"}`, string(returnBytes))
}

func TestWithReturnString(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	var returnString string
	resp := New().
		WithBaseURL(srv.URL).
		WithReturnString(&returnString).
		Get("/ready")

	assertEqual(t, http.StatusOK, resp.StatusCode)
	assertJSONEq(t, `{"status":"ok"}`, returnString)
}

func TestWithContentType(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	resp := New().WithBaseURL(srv.URL).WithContentType("multipart/form-data").Get("/ready")
	assertEqual(t, "multipart/form-data", resp.Header.Get("X-Content-Type"))
}

func TestWithReturnValueRaw(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	returnValue := struct {
		Status string
	}{}

	resp := New().
		WithBaseURL(srv.URL).
		WithReturnValueRaw(&returnValue).
		Get("/ready")

	assertEqual(t, http.StatusOK, resp.StatusCode)
	assertEqual(t, "ok", returnValue.Status)
}

func TestNewRequest(t *testing.T) {
	t.Parallel()

	j := `{"foo": ["bar"], "num": 1, "bool": true}`

	// string
	req := New().newRequest("PUT", "http://example.com", j)
	assertJSONEq(t, j, string(ReadBody(req)))

	// []byte
	req = New().newRequest("PUT", "http://example.com", []byte(j))
	assertJSONEq(t, j, string(ReadBody(req)))

	// io.Reader
	req = New().newRequest("PUT", "http://example.com", strings.NewReader(j))
	assertJSONEq(t, j, string(ReadBody(req)))

	// value
	obj := map[string]any{}
	Unmarshal([]byte(j), &obj)
	req = New().newRequest("PUT", "http://example.com", obj)
	assertJSONEq(t, j, string(ReadBody(req)))

	// body can be read twice
	assertJSONEq(t, j, string(ReadBody(req)))

	// nil
	req = New().newRequest("PUT", "http://example.com", nil)
	if ReadBody(req) != nil {
		t.Error("expected nil body")
	}

	// invalid url
	assertPanics(t, func() { New().newRequest("GET", string([]byte{0x00, 0x01}), nil) })

	// no host, no baseURL
	assertPanics(t, func() { New().newRequest("GET", "/", nil) })
}

func TestApplyHeadersToRequest(t *testing.T) {
	t.Parallel()

	client := New().WithHeader(http.Header{"X-Test": []string{"test"}}).WithContentType("application/xml")
	req := client.newRequest("GET", "http://example.com/", nil)
	assertEqual(t, "application/xml", req.Header.Get("Content-Type"))
	assertEqual(t, "test", req.Header.Get("X-Test"))

	// request headers are a copy; mutating them does not leak into the client
	req.Header.Set("X-Leak", "1")
	assertEqual(t, "", client.headers.Get("X-Leak"))
}

func TestAuthorizationIsSent(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	client := New().WithBaseURL(srv.URL).WithTokenFunc(fakeToken)

	resp := client.AsUser("42").Get("/ready")
	assertEqual(t, "Bearer 42:", resp.Header.Get("X-Authorization"))

	resp = client.AsAnonymous().Get("/ready")
	assertEqual(t, "", resp.Header.Get("X-Authorization"))
}

func TestGet(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	path := "/pages/" + pageID

	t.Run("manual envelope unmarshal", func(t *testing.T) {
		t.Parallel()

		env := &envelope{Data: &page{}}
		resp := New().WithBaseURL(srv.URL).Get(path)
		Unmarshal(ReadBody(resp), env)

		assertEqual(t, http.StatusOK, resp.StatusCode)
		assertEqual(t, pageID, env.Data.(*page).ID)
	})

	t.Run("automatic envelope unmarshal", func(t *testing.T) {
		t.Parallel()

		p := &page{}
		client := New().WithBaseURL(srv.URL)

		resp := client.WithReturnValue(p).Get(path)
		assertEqual(t, http.StatusOK, resp.StatusCode)
		assertEqual(t, pageID, p.ID)

		resp = client.ClearReturnValue().Get("/not-a-page")
		assertEqual(t, http.StatusTeapot, resp.StatusCode)
	})

	t.Run("return value is reset between requests", func(t *testing.T) {
		t.Parallel()

		p := &page{}
		client := New().WithBaseURL(srv.URL).WithReturnValue(p)

		client.Get(path)
		assertEqual(t, pageID, p.ID)

		client.Head("/ready")
		assertEqual(t, "", p.ID)
	})

	t.Run("full manual, read the response body yourself", func(t *testing.T) {
		t.Parallel()

		resp := New().WithBaseURL(srv.URL).Get(path)
		assertEqual(t, http.StatusOK, resp.StatusCode)

		js, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		env := &envelope{Data: &page{}}
		if err := json.Unmarshal(js, env); err != nil {
			t.Fatal(err)
		}
		assertEqual(t, pageID, env.Data.(*page).ID)
	})
}

func TestBodyMethods(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	path := "/pages/" + pageID

	tests := []struct {
		name       string
		send       func(c *Client, path string, body any) *http.Response
		wantMethod string
		wantStatus int
	}{
		{"post", (*Client).Post, http.MethodPost, http.StatusCreated},
		{"put", (*Client).Put, http.MethodPut, http.StatusOK},
		{"patch", (*Client).Patch, http.MethodPatch, http.StatusOK},
		{"do", func(c *Client, path string, body any) *http.Response {
			return c.Do(http.MethodPut, path, body)
		}, http.MethodPut, http.StatusOK},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			p := &page{}
			client := New().WithBaseURL(srv.URL).WithReturnValue(p)

			resp := test.send(client, path, pageJSON)
			assertEqual(t, test.wantStatus, resp.StatusCode)
			assertEqual(t, test.wantMethod, resp.Header.Get("X-Method"))
			assertJSONEq(t, pageJSON, resp.Header.Get("X-Body"))
			assertEqual(t, pageID, p.ID)

			resp = test.send(client.ClearReturnValue(), "/not-a-page", `[]`)
			assertEqual(t, http.StatusTeapot, resp.StatusCode)
		})
	}
}

func TestBodylessMethods(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	client := New().WithBaseURL(srv.URL)

	assertEqual(t, http.StatusNoContent, client.Head("/ready").StatusCode)
	assertEqual(t, http.StatusNoContent, client.Delete("/ready").StatusCode)
	assertEqual(t, http.MethodOptions, client.Options("/ready").Header.Get("X-Method"))
	assertEqual(t, http.MethodGet, client.Do(http.MethodGet, "/ready").Header.Get("X-Method"))

	resp := client.DeleteBody("/ready", pageJSON)
	assertEqual(t, http.StatusNoContent, resp.StatusCode)
	assertJSONEq(t, pageJSON, resp.Header.Get("X-Body"))
}

func TestPanicsOnTransportError(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	srv.Close()

	assertPanics(t, func() { New().WithBaseURL(srv.URL).Get("/ready") })
}

func TestMarshalPanics(t *testing.T) {
	t.Parallel()

	assertPanics(t, func() { Marshal(make(chan int)) })
	assertPanics(t, func() { Unmarshal([]byte("{"), &map[string]any{}) })
}
