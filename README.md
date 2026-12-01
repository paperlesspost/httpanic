# httpanic

[![Go Reference](https://pkg.go.dev/badge/github.com/paperlesspost/httpanic.svg)](https://pkg.go.dev/github.com/paperlesspost/httpanic)

An HTTP client for writing readable Go integration tests. Instead of returning
errors, it panics.

```go
user := &User{}
resp := httpanic.New().
	WithBaseURL(srv.URL).
	AsUser("42").
	WithReturnValue(user).
	Get("/users/42")

assert.Equal(t, http.StatusOK, resp.StatusCode)
assert.Equal(t, "Ada", user.Name)
```

Integration tests usually spend more lines on plumbing than on assertions:
build a request, marshal a body, set headers, check `err`, read the body,
check `err`, unmarshal, check `err`. In a test, any of those failing means the
environment is broken, not that the behavior under test is wrong. httpanic
removes the plumbing, so a test reads as what it does.

- **Chainable**: auth, headers, content type and return targets are set by chaining calls before the request.
- **Panics on error**: the test runner reports a panic as a failure with a stack trace.
- **Reads the body for you**: the response body is read and rewound, so you can read it again. You can also have it written into a `[]byte`, a `string`, or any value.
- **Unwraps envelopes**: `WithReturnValue` unwraps `{"data": ...}` responses. `WithReturnValueRaw` does not.
- **Bodies of any type**: pass a `string`, `[]byte` or `io.Reader` as-is, or any other value to be marshaled to JSON.
- **No dependencies**: standard library only.

## Install

```sh
go get github.com/paperlesspost/httpanic
```

## Usage

### Requests

```go
client := httpanic.New().WithBaseURL("localhost:8080") // scheme defaults to http

client.Get("/pages/123")
client.Post("/pages", newPage)          // marshaled to JSON
client.Put("/pages/123", `{"title":"x"}`)
client.Patch("/pages/123", []byte(`{}`))
client.Delete("/pages/123")
client.DeleteBody("/pages", ids)
client.Head("/ready")
client.Options("/pages")
client.Do("PROPFIND", "/dav")

// A full URL ignores the base URL.
client.Get("http://other-service/health")
```

### Authentication

Pass a `TokenFunc` that mints tokens for your app, usually a JWT signed with a
test key. `AsUser` and `AsAdmin` then switch between identities:

```go
client := httpanic.New().
	WithBaseURL(srv.URL).
	WithTokenFunc(func(user string, roles ...string) (string, error) {
		return testjwt.Sign(user, roles...)
	})

client.AsUser("42").Get("/me")                // Authorization: Bearer <token for 42>
client.AsUser("42", "editor").Get("/drafts")  // with roles
client.AsAdmin("1").Get("/admin")             // roles from WithAdminRoles, default "admin"
client.AsAnonymous().Get("/me")               // removes Authorization

// Or set a token directly:
client.WithBearerToken(token)
client.BearerToken() // the token currently set
```

Most codebases wrap `New` once, so tests don't repeat the setup:

```go
// package testhttp
func New() *httpanic.Client {
	return httpanic.New().WithBaseURL(os.Getenv("API_URL")).WithTokenFunc(mintJWT)
}
```

### Responses

```go
var page Page
client.WithReturnValue(&page).Get("/pages/123")    // body {"data": {...}} → page
client.WithReturnValueRaw(&page).Get("/pages/123") // body {...} → page
client.ClearReturnValue()                          // stop unmarshaling

var raw []byte
var s string
client.WithReturnBytes(&raw).WithReturnString(&s).Get("/ready")

// Or read the body yourself. ReadBody rewinds it, so it can be read again.
resp := client.Get("/pages/123")
httpanic.Unmarshal(httpanic.ReadBody(resp), &page)
```

Return targets are reset to their zero value before every request, so a
reused client never leaves you with stale data.

### Other options

```go
client.WithHeader(http.Header{"X-Request-Id": {"abc"}})
client.WithContentType("application/xml") // default application/json
client.WithHTTPClient(&http.Client{Timeout: 5 * time.Second})
```

A `Client` is not safe for concurrent use. Create one per test or goroutine.

httpanic is a test helper, not a production client. It panics, it defaults
to `http://`, it sends the Authorization header to whatever URL you give it,
and its panic messages include request and response bodies.

## License

[MIT](LICENSE)
