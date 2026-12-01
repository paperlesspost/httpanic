package httpanic_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/paperlesspost/httpanic"
)

func Example() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token-for-42" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"data": {"id": "42", "name": "Ada"}}`)
	}))
	defer srv.Close()

	// In real tests, mint a JWT signed with your test key here.
	mintToken := func(user string, roles ...string) (string, error) {
		return "token-for-" + user, nil
	}

	client := httpanic.New().
		WithBaseURL(srv.URL).
		WithTokenFunc(mintToken)

	resp := client.AsAnonymous().Get("/users/42")
	fmt.Println(resp.StatusCode)

	var user struct {
		ID   string
		Name string
	}
	resp = client.AsUser("42").WithReturnValue(&user).Get("/users/42")
	fmt.Println(resp.StatusCode, user.Name)

	// Output:
	// 401
	// 200 Ada
}
