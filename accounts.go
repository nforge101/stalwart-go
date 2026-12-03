package stalwart

import (
	"context"
	"encoding/json"
	"fmt"
)

const (
	// accountGetMethod is the JMAP method that reads accounts. Verified on
	// Stalwart v1.0.1.
	accountGetMethod = "x:Account/get"

	// maxAccountIDLen bounds the length of an account ID.
	maxAccountIDLen = 256
)

// accountGetProperties is the property list that Account reads request. It
// deliberately omits "credentials", so credential material is never sent to
// the SDK at all.
var accountGetProperties = []string{"@type", "name", "emailAddress", "domainId"}

// Account is a user account on the Stalwart server.
//
// Only fields verified against a real server are included, and none of them
// holds credential material: the SDK never requests the server's credentials
// property.
type Account struct {
	// ID is the server's identifier for the account. Use it with Get.
	ID string

	// Type is the account type reported by the server, for example "User".
	// The SDK supports user accounts; any other type is returned unchanged
	// so that callers can filter on it.
	Type string

	// Name is the account's login name. On a verified server it is the
	// local part of the email address, without "@" or a domain.
	Name string

	// EmailAddress is the account's primary email address.
	EmailAddress string

	// DomainID is the ID of the domain the account belongs to. Use it with
	// Client.Domains.
	DomainID string
}

// AccountService performs account operations. Obtain it with Client.Accounts.
//
// AccountService is safe for concurrent use, because the Client it wraps is.
type AccountService struct {
	client *Client
}

// Accounts returns the account operations for the client.
func (c *Client) Accounts() AccountService {
	return AccountService{client: c}
}

// accountWire is the JSON form of an account in an x:Account/get response.
type accountWire struct {
	ID           string `json:"id"`
	Type         string `json:"@type"`
	Name         string `json:"name"`
	EmailAddress string `json:"emailAddress"`
	DomainID     string `json:"domainId"`
}

// accountGetResult holds the arguments of an x:Account/get response.
type accountGetResult struct {
	List     []accountWire `json:"list"`
	NotFound []string      `json:"notFound"`
}

// List returns every account on the server. Stalwart returns all accounts in
// one response, so List does not paginate.
//
// List requires the sysAccountGet permission ("Accounts Management: Get
// accounts" in the WebUI). Without it, the error is a *MethodError whose
// Type is "forbidden", which matches ErrForbidden.
//
// List returns accounts of every type the server reports, including non-user
// accounts. Filter on Account.Type if only user accounts are wanted.
func (s AccountService) List(ctx context.Context) ([]Account, error) {
	raw, err := s.client.callJMAP(ctx, accountGetMethod, map[string]any{
		"ids":        nil,
		"properties": accountGetProperties,
	})
	if err != nil {
		return nil, err
	}

	var res accountGetResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("%w: account list has an unexpected shape", ErrDecode)
	}

	accounts := make([]Account, 0, len(res.List))
	for _, w := range res.List {
		a, err := toAccount(w)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, nil
}

// Get returns the account with the given ID.
//
// If the server does not have an account with that ID, Get returns
// ErrNotFound. An ID must be 1 to 256 printable ASCII characters with no
// spaces; Get reports an invalid ID without contacting the server.
func (s AccountService) Get(ctx context.Context, id string) (Account, error) {
	if err := validateAccountID(id); err != nil {
		return Account{}, err
	}

	raw, err := s.client.callJMAP(ctx, accountGetMethod, map[string]any{
		"ids":        []string{id},
		"properties": accountGetProperties,
	})
	if err != nil {
		return Account{}, err
	}

	var res accountGetResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return Account{}, fmt.Errorf("%w: account has an unexpected shape", ErrDecode)
	}
	if len(res.List) == 0 {
		return Account{}, ErrNotFound
	}
	if len(res.List) != 1 {
		return Account{}, fmt.Errorf("%w: expected one account, got %d", ErrDecode, len(res.List))
	}

	a, err := toAccount(res.List[0])
	if err != nil {
		return Account{}, err
	}
	if a.ID != id {
		return Account{}, fmt.Errorf("%w: returned account does not match the requested ID", ErrDecode)
	}
	return a, nil
}

// toAccount converts a wire account, requiring the ID, name, and email
// address that every account has on a verified server. The type and domain
// ID are passed through as reported.
func toAccount(w accountWire) (Account, error) {
	if w.ID == "" || w.Name == "" || w.EmailAddress == "" {
		return Account{}, fmt.Errorf("%w: account lacks an ID, name, or email address", ErrDecode)
	}
	return Account{
		ID:           w.ID,
		Type:         w.Type,
		Name:         w.Name,
		EmailAddress: w.EmailAddress,
		DomainID:     w.DomainID,
	}, nil
}

// validateAccountID reports whether id is an acceptable account ID. The ID
// is sent in the request body, not in the URL path, so this check guards
// against malformed input rather than path injection.
func validateAccountID(id string) error {
	if id == "" || len(id) > maxAccountIDLen || !isPrintableASCII(id) {
		return fmt.Errorf("stalwart: account ID must be 1 to %d printable ASCII characters without spaces", maxAccountIDLen)
	}
	return nil
}
