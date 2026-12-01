// Package httpanic is an HTTP client for writing readable integration tests.
//
// Every request method panics instead of returning an error, response bodies
// are read for you (and can be re-read), and responses can be unmarshaled
// straight into a value, unwrapping a {"data": ...} envelope when asked to:
//
//	user := &User{}
//	resp := httpanic.New().
//		WithBaseURL(srv.URL).
//		WithBearerToken(token).
//		WithReturnValue(user).
//		Get("/users/42")
//
//	if resp.StatusCode != http.StatusOK { ... }
//	fmt.Println(user.Name)
//
// Panicking keeps test code linear: a failed request is a broken test
// environment, not a condition the test should branch on. The Go test runner
// reports the panic and the stack trace as a test failure.
package httpanic

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
)

// TokenFunc returns a bearer token for the given user and roles. It is used by
// [Client.AsUser] and [Client.AsAdmin] to authenticate requests, typically by
// minting a JWT signed with a test key.
type TokenFunc func(user string, roles ...string) (string, error)

// A Client is a HTTP client which seeks to increase the ease of writing http integration tests.
// The goal is to easily write readable integration tests by providing a more user-friendly API for testing
// using the following patterns:
//
//   - Provide a simple method chaining API to further customize requests
//   - Automatically read response bodies and optionally unmarshal them to given pointer values
//   - Handle unwrapping a response envelope of {"data": ...}
//   - Panic on errors
//
// A Client is not safe for concurrent use; create one per goroutine.
type Client struct {
	baseURL    string
	httpClient *http.Client

	contentType string
	headers     http.Header

	tokenFunc  TokenFunc
	adminRoles []string

	returnBytes  *[]byte
	returnString *string
	returnValue  any

	hasDataEnvelope bool
}

type envelope struct {
	Data any
}

// New creates a new httpanic Client and defaults the content type to
// application/json but can be overwritten with [Client.WithContentType].
//
// Simple request:
//
//	resp := New().WithBaseURL("http://localhost:8080").Get("/pages/123")
//
// Request as a user (requires [Client.WithTokenFunc]):
//
//	resp := New().
//		WithBaseURL("http://localhost:8080").
//		WithTokenFunc(mintJWT).
//		AsUser("42").
//		Get("/pages/123")
//
// Update a page and unmarshal the result into a struct:
//
//	page := &Page{}
//	resp := New().
//		WithBaseURL("http://localhost:8080").
//		WithReturnValue(page).
//		Put("/pages/123", update)
func New() *Client {
	var client = new(Client)

	client.headers = make(http.Header)
	client.contentType = "application/json"
	client.httpClient = http.DefaultClient
	client.adminRoles = []string{"admin"}

	return client
}

// WithHTTPClient sets the *http.Client used to send requests. Defaults to
// [http.DefaultClient].
func (c *Client) WithHTTPClient(hc *http.Client) *Client {
	c.httpClient = hc
	return c
}

// WithTokenFunc sets the function [Client.AsUser] and [Client.AsAdmin] use to
// generate bearer tokens.
func (c *Client) WithTokenFunc(fn TokenFunc) *Client {
	c.tokenFunc = fn
	return c
}

// WithAdminRoles sets the roles [Client.AsAdmin] requests from the
// [TokenFunc]. Defaults to "admin".
func (c *Client) WithAdminRoles(roles ...string) *Client {
	c.adminRoles = roles
	return c
}

// WithBearerToken sets the Authorization header to "Bearer <token>".
func (c *Client) WithBearerToken(token string) *Client {
	c.headers.Set("Authorization", "Bearer "+token)
	return c
}

// AsUser generates a token for the given user and roles with the
// [TokenFunc] set by [Client.WithTokenFunc] and sets it as the
// Authorization header. AsUser panics if no TokenFunc is set.
func (c *Client) AsUser(user string, roles ...string) *Client {
	if c.tokenFunc == nil {
		panic("httpanic: AsUser requires a TokenFunc, see WithTokenFunc")
	}

	token, err := c.tokenFunc(user, roles...)
	if err != nil {
		panic(err)
	}

	return c.WithBearerToken(token)
}

// AsAdmin works like [Client.AsUser] with the roles set by
// [Client.WithAdminRoles].
func (c *Client) AsAdmin(user string) *Client {
	return c.AsUser(user, c.adminRoles...)
}

// AsAnonymous returns the client without the Authorization Header.
func (c *Client) AsAnonymous() *Client {
	c.headers.Del("Authorization")
	return c
}

// BearerToken returns the bearer token currently set on the Authorization
// header, or "" if there is none.
func (c *Client) BearerToken() string {
	return strings.TrimPrefix(c.headers.Get("Authorization"), "Bearer ")
}

// WithBaseURL sets the base URL for all requests.  If a full url is passed to
// the request methods, the base url will be ignored.
// Scheme will automatically be set to http if only hostname is provided for baseURL.
func (c *Client) WithBaseURL(baseURL string) *Client {
	u, err := url.Parse(baseURL)
	if err != nil {
		panic(err)
	}

	if u.Scheme == "" {
		baseURL = "http://" + baseURL
	}

	c.baseURL = baseURL
	return c
}

// ClearReturnValue sets the return value to nil so that the same client can be reused
// with no return value.
func (c *Client) ClearReturnValue() *Client {
	c.returnValue = nil
	return c
}

// WithContentType overrides the default Content-Type of application/json.
func (c *Client) WithContentType(contentType string) *Client {
	c.contentType = contentType
	return c
}

// WithHeader sets the given headers on the request. This will merge with any existing headers
// that may have been set by other methods i.e. [Client.AsUser], [Client.AsAdmin], etc.
//
// Note on Content-Type:
// If you want to set the Content-Type, use [Client.WithContentType] instead as it will override Content-Type
// set here.
func (c *Client) WithHeader(headers http.Header) *Client {
	// dont simply assign c.headers to headers in case they may
	// have already called one of the other methods that sets headers
	for k, v := range headers {
		c.headers[http.CanonicalHeaderKey(k)] = v
	}
	return c
}

// WithReturnValue uses the given pointer value to unmarshal the response body into,
// unwrapping a response envelope of `{"data": ...}`. Use [Client.WithReturnValueRaw]
// for responses without an envelope.
func (c *Client) WithReturnValue(v any) *Client {
	if reflect.TypeOf(v).Kind() != reflect.Ptr {
		panic("Error: returnValue must be a pointer")
	}
	c.returnValue = v
	c.hasDataEnvelope = true
	return c
}

// WithReturnBytes uses the given []byte ptr to put the response body into.
func (c *Client) WithReturnBytes(v *[]byte) *Client {
	c.returnBytes = v
	return c
}

// WithReturnString uses the given string ptr to put the response body into.
func (c *Client) WithReturnString(v *string) *Client {
	c.returnString = v
	return c
}

// WithReturnValueRaw works like [Client.WithReturnValue] but disables the automatic unwrapping
// of the `{"data": ...}` response envelope.
func (c *Client) WithReturnValueRaw(v any) *Client {
	if reflect.TypeOf(v).Kind() != reflect.Ptr {
		panic("Error: returnValue must be a pointer")
	}
	c.returnValue = v
	c.hasDataEnvelope = false
	return c
}

// Get sends a GET request to the given URL. Get panics on error.
// There are several optional methods that can be chained to further
// customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.Get].
//
// Manual unmarshal example:
//
//	resp := New().Get("http://localhost/pages/123")
//
//	var body struct{ Data *Page }
//	Unmarshal(ReadBody(resp), &body)
//	fmt.Println(body.Data.ID) // 123
//
// Automatic unmarshal & envelope handling example:
//
//	page := &Page{}
//	New().WithReturnValue(page).Get("http://localhost/pages/123")
//
//	fmt.Println(page.ID) // 123
func (c *Client) Get(path string) *http.Response {
	req := c.newRequest(http.MethodGet, path, nil)
	return c.do(req)
}

// Post sends a POST request to the given URL with the given body. The body accepts
// nil, string, []byte, io.Reader, or any value that can be marshaled into json.
// Post panics on error. There are several optional methods that can be chained
// to further customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.Post].
func (c *Client) Post(path string, body any) *http.Response {
	req := c.newRequest(http.MethodPost, path, body)
	return c.do(req)
}

// Put sends a PUT request to the given URL with the given body. The body accepts
// nil, string, []byte, io.Reader, or any value that can be marshaled into json.
// Put panics on error. There are several optional methods that can be chained
// to further customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.Put].
func (c *Client) Put(path string, body any) *http.Response {
	req := c.newRequest(http.MethodPut, path, body)
	return c.do(req)
}

// Head sends a HEAD request to the given URL. Head panics on error.
// There are several optional methods that can be chained to further
// customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.Head].
func (c *Client) Head(path string) *http.Response {
	req := c.newRequest(http.MethodHead, path, nil)
	return c.do(req)
}

// Patch sends a PATCH request to the given URL. PATCH panics on error.
// There are several optional methods that can be chained to further
// customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.Patch].
func (c *Client) Patch(path string, body any) *http.Response {
	req := c.newRequest(http.MethodPatch, path, body)
	return c.do(req)
}

// Delete sends a DELETE request to the given URL. Delete panics on error.
// There are several optional methods that can be chained to further
// customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.Delete].
func (c *Client) Delete(path string) *http.Response {
	req := c.newRequest(http.MethodDelete, path, nil)
	return c.do(req)
}

// DeleteBody sends a DELETE request to the given URL with a body payload. Delete panics on error.
// There are several optional methods that can be chained to further
// customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.DeleteBody].
func (c *Client) DeleteBody(path string, body any) *http.Response {
	req := c.newRequest(http.MethodDelete, path, body)
	return c.do(req)
}

// Options sends an Options request to the given URL. Options panics on error.
// There are several optional methods that can be chained to further
// customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.Options].
func (c *Client) Options(path string) *http.Response {
	req := c.newRequest(http.MethodOptions, path, nil)
	return c.do(req)
}

// Do sends a request with the given method, url, and an optional body. Do panics on error.
// There are several optional methods that can be chained to further
// customize the request, e.g. [Client.AsUser], [Client.WithReturnValue], etc. These methods
// must be chained after [New] and before [Client.Do].
func (c *Client) Do(method, path string, body ...any) *http.Response {
	var b any
	if len(body) > 0 {
		b = body[0]
	}
	req := c.newRequest(method, path, b)
	return c.do(req)
}

// ReadBody reads the body of the given *http.Request or *http.Response and
// returns it as a byte slice. The body is rewound so it can be read again.
// ReadBody panics on error.
func ReadBody(r any) []byte {
	return readBody(r)
}

// newRequest creates a new http.Request with the given method, url, and body.
// body can be nil, string, []byte, or io.Reader.  If body is not nil, it will be
// converted to json as an io.Reader. Any headers set previously will be applied
// to the request.
//
// newRequest panics on error.
func (c *Client) newRequest(method, path string, body any) *http.Request {
	var rbody io.Reader

	switch b := body.(type) {
	case nil:
		rbody = nil
	case string:
		rbody = strings.NewReader(b)
	case []byte:
		rbody = bytes.NewReader(b)
	case io.Reader:
		rbody = b
	default:
		j := Marshal(b)
		rbody = bytes.NewReader(j)
	}

	u, err := url.Parse(path)
	if err != nil {
		panic(err)
	}
	if u.Host == "" {
		if c.baseURL == "" {
			panic(fmt.Sprintf("host is required when baseURL is not set: %s", path))
		}
		path = c.baseURL + path
	}

	req, err := http.NewRequestWithContext(context.Background(), method, path, rbody)
	if err != nil {
		panic(err)
	}

	req.Header = c.headers.Clone()
	req.Header.Set("Content-Type", c.contentType)

	return req
}

// clear resets the return values to their zero values
// to avoid conflicts with previous request.
func (c *Client) clear() {
	if c.returnBytes != nil {
		*c.returnBytes = []byte{}
	}

	if c.returnString != nil {
		*c.returnString = ""
	}

	if c.returnValue != nil {
		v := reflect.ValueOf(c.returnValue)
		// v is guaranteed to be a pointer [WithReturnValue] and [WithReturnValueRaw] enforce this
		v.Elem().Set(reflect.Zero(v.Elem().Type()))
	}
}

// do sends the given request, returns the response and optionally
// marshals the response body into the return value set by [Client.WithReturnValue].
// do panics on error.
func (c *Client) do(req *http.Request) *http.Response {
	c.clear()

	resp, err := c.httpClient.Do(req)
	if err != nil {
		panic(err)
	}

	body := readBody(resp)

	if c.returnBytes != nil {
		*c.returnBytes = body
	}

	if c.returnString != nil {
		*c.returnString = string(body)
	}

	if len(body) > 0 && c.returnValue != nil {
		if c.hasDataEnvelope {
			Unmarshal(body, &envelope{Data: c.returnValue})
		} else {
			Unmarshal(body, c.returnValue)
		}
	}

	return resp
}

// readBody reads the body of the given a request or response and returns it as a byte slice.
// The io.Reader will be rewound so it can be read again.
// readBody panics on error.
func readBody(r any) []byte {
	var body *io.ReadCloser
	switch r := r.(type) {
	case nil:
		return nil
	case *http.Request:
		body = &r.Body
	case *http.Response:
		body = &r.Body
	default:
		panic(fmt.Sprintf("httpanic: cannot read body of %T", r))
	}

	if *body == nil {
		return nil
	}

	b, err := io.ReadAll(*body)
	if err != nil {
		panic(err)
	}
	_ = (*body).Close()
	*body = io.NopCloser(bytes.NewReader(b))

	return b
}
