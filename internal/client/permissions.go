package client

import (
	"context"
	"encoding/json"
	"fmt"
)

// PublishDefaults publishes a scope's baseline permissions (its defaults.json)
// via PUT /api/v2/_admin/{scope}/table-manager/defaults.
//
// permissions maps each route name to the list of baseline permission tokens
// granted to every authenticated contact for that route (e.g.
// {"case": ["team", "write", "create"]}). allowSelfRegister toggles
// self-registration for citizen-facing scopes. companyModel is optional —
// nil publishes the classic parent-account (multi-contact) model. join is
// optional — nil means registration just provisions an unlinked contact.
// contactEmailColumn names the contact column people sign in with — empty
// leaves it out, so the API uses emailaddress1. contactFilters are extra OData
// conditions a contact must meet to sign in — empty leaves them out.
// inviteURL and inviteBatchURL are the portal pages an invite's link and an
// invite batch's link open — empty leaves each out. events is the scope's
// portal events as a JSON object — nil leaves them out.
func (c *Client) PublishDefaults(ctx context.Context, scope string, permissions map[string][]string, allowSelfRegister bool, companyModel *CompanyModel, join *JoinConfig, contactEmailColumn string, contactFilters []string, inviteURL string, inviteBatchURL string, events json.RawMessage) (*PublishDefaultsResponse, error) {
	url := c.adminURL(scope, "table-manager/defaults")
	if permissions == nil {
		permissions = map[string][]string{}
	}
	body := PublishDefaultsRequest{
		Permissions:        permissions,
		AllowSelfRegister:  allowSelfRegister,
		CompanyModel:       companyModel,
		Join:               join,
		ContactEmailColumn: contactEmailColumn,
		ContactFilters:     contactFilters,
		InviteURL:          inviteURL,
		InviteBatchURL:     inviteBatchURL,
		Events:             events,
	}
	var resp PublishDefaultsResponse
	if err := c.doJSON(ctx, "PUT", scope, url, body, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetScopes returns all available scopes.
func (c *Client) GetScopes(ctx context.Context) (*ScopesResponse, error) {
	// The scopes listing is exposed at /api/v2/_admin/scopes (no scope
	// segment). It is public: it says where each scope signs in, so it has to
	// be readable before signing in.
	url := fmt.Sprintf("%s/api/v2/_admin/scopes", c.BaseURL)
	var resp ScopesResponse
	if err := c.doJSON(ctx, "GET", "", url, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
