package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPublishDefaults(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody PublishDefaultsRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "published"})
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	perms := map[string][]string{"case": {"team", "write", "create"}}
	resp, err := c.PublishDefaults(context.Background(), "default", perms, true, nil, nil, "", nil, "", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotMethod != http.MethodPut {
		t.Errorf("expected PUT, got %s", gotMethod)
	}
	if gotPath != "/api/v2/_admin/default/table-manager/defaults" {
		t.Errorf("unexpected path: %s", gotPath)
	}
	if !gotBody.AllowSelfRegister {
		t.Errorf("expected allowSelfRegister true")
	}
	if got := gotBody.Permissions["case"]; len(got) != 3 {
		t.Errorf("expected 3 case permissions, got %v", got)
	}
	if gotBody.CompanyModel != nil {
		t.Errorf("expected no companyModel when nil, got %+v", gotBody.CompanyModel)
	}
	if resp.Message != "published" {
		t.Errorf("expected message 'published', got %q", resp.Message)
	}
}

func TestPublishDefaultsCompanyModel(t *testing.T) {
	var gotBody PublishDefaultsRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	cm := &CompanyModel{
		Strategy:           "associated-accounts",
		AssociatedAccounts: &AssociatedAccountsQuery{Relationship: "cr_contact_accounts"},
	}
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, cm, nil, "", nil, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotBody.CompanyModel == nil {
		t.Fatalf("expected companyModel in request body")
	}
	if gotBody.CompanyModel.Strategy != "associated-accounts" {
		t.Errorf("unexpected strategy: %s", gotBody.CompanyModel.Strategy)
	}
	if gotBody.CompanyModel.AssociatedAccounts == nil ||
		gotBody.CompanyModel.AssociatedAccounts.Relationship != "cr_contact_accounts" {
		t.Errorf("unexpected associatedAccounts: %+v", gotBody.CompanyModel.AssociatedAccounts)
	}
}

func TestPublishDefaultsJoin(t *testing.T) {
	var gotBody PublishDefaultsRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	join := &JoinConfig{Strategy: "domain-list", DomainField: "new_portaldomains", RequireMatch: true}
	if _, err := c.PublishDefaults(context.Background(), "default", nil, true, nil, join, "", nil, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotBody.Join == nil {
		t.Fatalf("expected join in request body")
	}
	if gotBody.Join.Strategy != "domain-list" {
		t.Errorf("unexpected strategy: %s", gotBody.Join.Strategy)
	}
	if gotBody.Join.DomainField != "new_portaldomains" {
		t.Errorf("unexpected domainField: %s", gotBody.Join.DomainField)
	}
	if !gotBody.Join.RequireMatch {
		t.Errorf("expected requireMatch true")
	}
}

func TestPublishDefaultsNilPermissions(t *testing.T) {
	var gotBody map[string]json.RawMessage

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := gotBody["permissions"]; !ok {
		t.Errorf("expected permissions key to be present even when nil")
	}
}

func TestPublishDefaultsContactEmailColumn(t *testing.T) {
	var gotBody PublishDefaultsRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "emailaddress2", nil, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotBody.ContactEmailColumn != "emailaddress2" {
		t.Errorf("expected contactEmailColumn emailaddress2, got %q", gotBody.ContactEmailColumn)
	}
}

// Unset, the key is left out, so the API keeps signing people in with emailaddress1.
func TestPublishDefaultsOmitsUnsetContactEmailColumn(t *testing.T) {
	var gotBody map[string]json.RawMessage

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := gotBody["contactEmailColumn"]; ok {
		t.Errorf("expected no contactEmailColumn key when unset, got %s", gotBody["contactEmailColumn"])
	}
}

func TestPublishDefaultsContactFilters(t *testing.T) {
	var gotBody PublishDefaultsRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	filters := []string{"cpa_portaluser eq true"}
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", filters, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(gotBody.ContactFilters) != 1 || gotBody.ContactFilters[0] != "cpa_portaluser eq true" {
		t.Errorf("expected contactFilters [cpa_portaluser eq true], got %v", gotBody.ContactFilters)
	}
}

// Unset, the key is left out, so every active contact with the email still signs in.
func TestPublishDefaultsOmitsUnsetContactFilters(t *testing.T) {
	var gotBody map[string]json.RawMessage

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := gotBody["contactFilters"]; ok {
		t.Errorf("expected no contactFilters key when unset, got %s", gotBody["contactFilters"])
	}
}

// invite_url goes as inviteUrl when set and is left out when not, so a scope
// without invites publishes exactly what it did before.
func TestPublishDefaultsInviteURL(t *testing.T) {
	var gotBody map[string]json.RawMessage

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	const url = "https://portal.example.gov.uk/invite#token={token}"
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, url, "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := string(gotBody["inviteUrl"]); got != `"`+url+`"` {
		t.Errorf("inviteUrl = %s, want %q", got, url)
	}

	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := gotBody["inviteUrl"]; ok {
		t.Errorf("inviteUrl sent when unset: %s", gotBody["inviteUrl"])
	}
}

// invite_batch_url goes as inviteBatchUrl when set and is left out when not,
// and travels beside inviteUrl without touching it.
func TestPublishDefaultsInviteBatchURL(t *testing.T) {
	var gotBody map[string]json.RawMessage

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	const inviteURL = "https://portal.example.gov.uk/invite#token={token}"
	const batchURL = "https://portal.example.gov.uk/invite#batch={token}"
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, inviteURL, batchURL, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := string(gotBody["inviteBatchUrl"]); got != `"`+batchURL+`"` {
		t.Errorf("inviteBatchUrl = %s, want %q", got, batchURL)
	}
	if got := string(gotBody["inviteUrl"]); got != `"`+inviteURL+`"` {
		t.Errorf("inviteUrl = %s, want %q", got, inviteURL)
	}

	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, inviteURL, "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := gotBody["inviteBatchUrl"]; ok {
		t.Errorf("inviteBatchUrl sent when unset: %s", gotBody["inviteBatchUrl"])
	}
}

// events_json goes as the events object, exactly as written, so the API sees
// the same types the configuration has (true stays a boolean, "{now}" a string).
func TestPublishDefaultsEvents(t *testing.T) {
	var gotBody map[string]json.RawMessage

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	events := json.RawMessage(`{"firstSignIn":{"setColumns":{"new_portaluser":true,"new_portalfirstsignin":"{now}"}}}`)
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, "", "", events); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var got map[string]map[string]map[string]any
	if err := json.Unmarshal(gotBody["events"], &got); err != nil {
		t.Fatalf("events not sent as an object: %s (%v)", gotBody["events"], err)
	}
	columns := got["firstSignIn"]["setColumns"]
	if columns["new_portaluser"] != true || columns["new_portalfirstsignin"] != "{now}" {
		t.Errorf("expected the events object as written, got %s", gotBody["events"])
	}
}

// Unset, the key is left out, so the scope writes nothing when people sign in.
func TestPublishDefaultsOmitsUnsetEvents(t *testing.T) {
	var gotBody map[string]json.RawMessage

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	if _, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, "", "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := gotBody["events"]; ok {
		t.Errorf("expected no events key when unset, got %s", gotBody["events"])
	}
}

// The API's save warnings come back, for the resource to show on the apply.
func TestPublishDefaultsWarnings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"message":"Updated","warnings":["events.visit.createRow: the odd duplicate row"]}`))
	}))
	defer server.Close()

	c := NewClient(server.URL, "key")
	resp, err := c.PublishDefaults(context.Background(), "default", nil, false, nil, nil, "", nil, "", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Warnings) != 1 || resp.Warnings[0] != "events.visit.createRow: the odd duplicate row" {
		t.Errorf("expected the API's warning, got %v", resp.Warnings)
	}
}
