package stalwart

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// accountResponse wraps args in a successful x:Account/get method response.
func accountResponse(args string) string {
	return `{"methodResponses":[["x:Account/get",` + args + `,"c1"]]}`
}

// checkAccountProperties fails the test if the request arguments do not ask
// for exactly the properties the SDK exposes. In particular, "credentials"
// must never be requested.
func checkAccountProperties(t *testing.T, args map[string]any) {
	t.Helper()
	raw, _ := args["properties"].([]any)
	props := make([]string, 0, len(raw))
	for _, p := range raw {
		s, _ := p.(string)
		props = append(props, s)
	}
	if !slices.Equal(props, accountGetProperties) {
		t.Errorf("properties = %v, want %v", props, accountGetProperties)
	}
	if slices.Contains(props, "credentials") {
		t.Error("properties must never include credentials")
	}
}

func TestAccountsList_RequestAndResult(t *testing.T) {
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		name, args := readCall(t, r)
		if name != accountGetMethod {
			t.Errorf("method = %q, want %q", name, accountGetMethod)
		}
		if args["ids"] != nil {
			t.Errorf("ids = %v, want null to list all accounts", args["ids"])
		}
		checkAccountProperties(t, args)
		writeJSONBody(w, accountResponse(`{"list":[{"id":"a1","@type":"User","name":"alice","emailAddress":"alice@example.com","domainId":"d1"},{"id":"a2","@type":"Group","name":"team","emailAddress":"team@example.com","domainId":"d1"}],"notFound":[]}`))
	})
	c := newTestClient(t, srv, nil, "")

	accounts, err := c.Accounts().List(context.Background())
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	want := []Account{
		{ID: "a1", Type: "User", Name: "alice", EmailAddress: "alice@example.com", DomainID: "d1"},
		{ID: "a2", Type: "Group", Name: "team", EmailAddress: "team@example.com", DomainID: "d1"},
	}
	if !slices.Equal(accounts, want) {
		t.Errorf("List = %+v, want %+v (non-user accounts are returned with their type)", accounts, want)
	}
}

func TestAccountsList_Empty(t *testing.T) {
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSONBody(w, accountResponse(`{"list":[],"notFound":[]}`))
	})
	c := newTestClient(t, srv, nil, "")

	accounts, err := c.Accounts().List(context.Background())
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("List returned %d accounts, want none", len(accounts))
	}
}

func TestAccountsList_MalformedAccount(t *testing.T) {
	tests := []struct {
		name string
		args string
	}{
		{"missing ID", `{"list":[{"@type":"User","name":"alice","emailAddress":"alice@example.com","domainId":"d1"}],"notFound":[]}`},
		{"missing name", `{"list":[{"id":"a1","@type":"User","emailAddress":"alice@example.com","domainId":"d1"}],"notFound":[]}`},
		{"missing email address", `{"list":[{"id":"a1","@type":"User","name":"alice","domainId":"d1"}],"notFound":[]}`},
		{"list is not an array", `{"list":"oops","notFound":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSONBody(w, accountResponse(tt.args))
			})
			c := newTestClient(t, srv, nil, "")

			_, err := c.Accounts().List(context.Background())
			if !errors.Is(err, ErrDecode) {
				t.Fatalf("error = %v, want one matching ErrDecode", err)
			}
		})
	}
}

func TestAccountsList_Forbidden(t *testing.T) {
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSONBody(w, `{"methodResponses":[["error",{"type":"forbidden","description":"no access"},"c1"]]}`)
	})
	c := newTestClient(t, srv, nil, "")

	_, err := c.Accounts().List(context.Background())
	var methodErr *MethodError
	if !errors.As(err, &methodErr) {
		t.Fatalf("error = %v, want *MethodError", err)
	}
	if !errors.Is(err, ErrForbidden) {
		t.Error("error does not match ErrForbidden")
	}
}

func TestAccountsGet_RequestAndResult(t *testing.T) {
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		name, args := readCall(t, r)
		if name != accountGetMethod {
			t.Errorf("method = %q, want %q", name, accountGetMethod)
		}
		if ids, _ := args["ids"].([]any); len(ids) != 1 || ids[0] != "a1" {
			t.Errorf("ids = %v, want [a1]", args["ids"])
		}
		checkAccountProperties(t, args)
		writeJSONBody(w, accountResponse(`{"list":[{"id":"a1","@type":"User","name":"alice","emailAddress":"alice@example.com","domainId":"d1"}],"notFound":[]}`))
	})
	c := newTestClient(t, srv, nil, "")

	a, err := c.Accounts().Get(context.Background(), "a1")
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	want := Account{ID: "a1", Type: "User", Name: "alice", EmailAddress: "alice@example.com", DomainID: "d1"}
	if a != want {
		t.Errorf("Get = %+v, want %+v", a, want)
	}
}

func TestAccountsGet_NotFound(t *testing.T) {
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSONBody(w, accountResponse(`{"list":[],"notFound":["missing"]}`))
	})
	c := newTestClient(t, srv, nil, "")

	_, err := c.Accounts().Get(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
	if errors.Is(err, ErrDecode) {
		t.Error("not-found error also matches ErrDecode")
	}
}

func TestAccountsGet_HTTPNotFoundIsNotErrNotFound(t *testing.T) {
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "no such resource")
	})
	c := newTestClient(t, srv, nil, "")

	_, err := c.Accounts().Get(context.Background(), "a1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
		t.Fatalf("error = %v, want *APIError with status 404", err)
	}
	if errors.Is(err, ErrNotFound) {
		t.Error("HTTP 404 matched ErrNotFound; only a server-reported missing account should")
	}
}

func TestAccountsGet_MismatchedOrExtraAccounts(t *testing.T) {
	tests := []struct {
		name string
		args string
	}{
		{"different ID returned", `{"list":[{"id":"other","@type":"User","name":"alice","emailAddress":"alice@example.com","domainId":"d1"}],"notFound":[]}`},
		{"two accounts returned", `{"list":[{"id":"a1","@type":"User","name":"alice","emailAddress":"alice@example.com","domainId":"d1"},{"id":"a1","@type":"User","name":"alice2","emailAddress":"alice2@example.com","domainId":"d1"}],"notFound":[]}`},
		{"account missing email address", `{"list":[{"id":"a1","@type":"User","name":"alice","domainId":"d1"}],"notFound":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSONBody(w, accountResponse(tt.args))
			})
			c := newTestClient(t, srv, nil, "")

			_, err := c.Accounts().Get(context.Background(), "a1")
			if !errors.Is(err, ErrDecode) {
				t.Fatalf("error = %v, want one matching ErrDecode", err)
			}
		})
	}
}

func TestAccountsGet_Forbidden(t *testing.T) {
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSONBody(w, `{"methodResponses":[["error",{"type":"forbidden"},"c1"]]}`)
	})
	c := newTestClient(t, srv, nil, "")

	_, err := c.Accounts().Get(context.Background(), "a1")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("error = %v, want ErrForbidden", err)
	}
	if errors.Is(err, ErrNotFound) {
		t.Error("forbidden error matched ErrNotFound")
	}
}

// TestAccountsGet_InvalidIDSendsNoRequest checks that an unacceptable ID is
// rejected locally, before any request reaches the server.
func TestAccountsGet_InvalidIDSendsNoRequest(t *testing.T) {
	var hits atomic.Int32
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeJSONBody(w, accountResponse(`{"list":[],"notFound":[]}`))
	})
	c := newTestClient(t, srv, nil, "")

	invalid := []string{
		"",
		"has space",
		"tab\there",
		"id\x01",
		"café",
		strings.Repeat("a", maxAccountIDLen+1),
	}
	for _, id := range invalid {
		_, err := c.Accounts().Get(context.Background(), id)
		if err == nil {
			t.Errorf("Get(%q) returned no error", id)
		}
		if errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) reported not found; an invalid ID is not a missing account", id)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("server received %d requests for invalid IDs, want none", n)
	}
}

func TestAccountsGet_MaxLengthIDAccepted(t *testing.T) {
	id := strings.Repeat("a", maxAccountIDLen)
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSONBody(w, accountResponse(`{"list":[{"id":"`+id+`","@type":"User","name":"alice","emailAddress":"alice@example.com","domainId":"d1"}],"notFound":[]}`))
	})
	c := newTestClient(t, srv, nil, "")

	a, err := c.Accounts().Get(context.Background(), id)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if a.ID != id {
		t.Errorf("Get returned ID of length %d, want %d", len(a.ID), len(id))
	}
}

// TestAccountsRequestNeverAsksForCredentials decodes the raw request body
// and confirms that no account operation asks the server for credential
// material.
func TestAccountsRequestNeverAsksForCredentials(t *testing.T) {
	var bodies [][]byte
	srv := startTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, b)
		var req struct {
			MethodCalls [][]json.RawMessage `json:"methodCalls"`
		}
		_ = json.Unmarshal(b, &req)
		writeJSONBody(w, accountResponse(`{"list":[],"notFound":[]}`))
	})
	c := newTestClient(t, srv, nil, "")

	if _, err := c.Accounts().List(context.Background()); err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if _, err := c.Accounts().Get(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get returned error: %v", err)
	}
	for i, b := range bodies {
		if strings.Contains(string(b), "credentials") {
			t.Errorf("request %d asks for credentials", i)
		}
	}
}
