package client

import "encoding/json"

// APIError represents an error response from the API.
type APIError struct {
	StatusCode int    `json:"statusCode"`
	Error      string `json:"error"`
	Message    string `json:"message"`
}

func (e *APIError) String() string {
	return e.Message
}

// --- Table Types ---

// TableDefinition represents a table as returned by GET /table-definitions.
type TableDefinition struct {
	RouteName            string          `json:"routeName"`
	Source               string          `json:"source"`
	Description          string          `json:"description,omitempty"`
	Icon                 string          `json:"icon,omitempty"`
	DataverseTable       string          `json:"dataverseTable"`
	DataverseLogicalName string          `json:"dataverseLogicalName"`
	RequiredPermission   string          `json:"requiredPermission"`
	PrimaryKey           string          `json:"primaryKey"`
	FieldCount           int             `json:"fieldCount"`
	Fields               json.RawMessage `json:"fields,omitempty"`
}

// TableDefinitionsResponse is the response from GET /table-definitions.
type TableDefinitionsResponse struct {
	Definitions []TableDefinition `json:"definitions"`
}

// DraftInfo represents metadata about a draft.
type DraftInfo struct {
	RouteName  string `json:"routeName"`
	Entity     string `json:"entity,omitempty"`
	Scope      string `json:"scope"`
	UpdatedAt  string `json:"updatedAt"`
	UpdatedBy  string `json:"updatedBy"`
	ChangeType string `json:"changeType"`
}

// TableManagerResponse is the response from GET /table-manager/{table}.
type TableManagerResponse struct {
	Source string          `json:"source"`
	Draft  *DraftInfo      `json:"draft"`
	Schema json.RawMessage `json:"schema"`
	// Derived is what the API filled in on save and left out of Schema
	// (Contact API #465). An older API answers without it and returns derived
	// values inside Schema, as if they had been written.
	Derived *DerivedState `json:"derived,omitempty"`
}

// DerivedState is what an admin table GET reports beside the schema.
type DerivedState struct {
	BindFields map[string]string `json:"bindFields"`
}

// SaveDraftResponse is the response from PUT /table-manager/{table}.
type SaveDraftResponse struct {
	Message    string          `json:"message"`
	Draft      *DraftInfo      `json:"draft"`
	Validation *ValidationInfo `json:"validation,omitempty"`
	// Warnings are the API's config-rule warnings: saved, but worth fixing.
	Warnings []ConfigFinding `json:"warnings,omitempty"`
}

// ConfigFinding is one config-rule finding. A save is refused (400) on an
// error, so a saved draft only ever carries warnings.
type ConfigFinding struct {
	Rule     string  `json:"rule"`
	Severity string  `json:"severity"`
	Subject  string  `json:"subject"`
	Route    *string `json:"route"`
	Message  string  `json:"message"`
}

// ValidationInfo represents validation results.
type ValidationInfo struct {
	Valid    bool              `json:"valid"`
	Errors   []ValidationIssue `json:"errors"`
	Warnings []ValidationIssue `json:"warnings"`
}

// ValidationIssue is one validation finding against a schema.
type ValidationIssue struct {
	Severity string `json:"severity"`
	Field    string `json:"field"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// RouteError is a per-route failure in a publish, unpublish or remove response.
type RouteError struct {
	RouteName string `json:"routeName"`
	Error     string `json:"error"`
}

// PublishResponse is the response from POST /table-manager/publish.
type PublishResponse struct {
	Message    string                     `json:"message"`
	Published  []string                   `json:"published"`
	Errors     []RouteError               `json:"errors"`
	Validation map[string]*ValidationInfo `json:"validation,omitempty"`
}

// PublishRequest is the request body for POST /table-manager/publish.
type PublishRequest struct {
	Tables []string `json:"tables"`
}

// UnpublishRequest is the request body for POST /table-manager/unpublish.
type UnpublishRequest struct {
	Tables []string `json:"tables"`
}

// UnpublishResponse is the response from POST /table-manager/unpublish.
type UnpublishResponse struct {
	Message     string       `json:"message"`
	Unpublished []string     `json:"unpublished"`
	Errors      []RouteError `json:"errors"`
}

// RemoveRequest is the request body for POST /table-manager/remove.
type RemoveRequest struct {
	Tables []string `json:"tables"`
}

// RemoveResponse is the response from POST /table-manager/remove.
type RemoveResponse struct {
	Message string       `json:"message"`
	Removed []string     `json:"removed"`
	Errors  []RouteError `json:"errors"`
}

// DeleteRecycledResponse is the response from DELETE /table-manager/recycled/{table}.
type DeleteRecycledResponse struct {
	Message   string `json:"message"`
	RouteName string `json:"routeName"`
}

// --- Custom API Types ---

// CustomApiDefinition represents a custom API as returned by GET /custom-api-definitions.
// Tiers, Target, CallerParameters and OwnershipCheck are null when the
// definition doesn't set them; a definition without Tiers is a legacy one.
type CustomApiDefinition struct {
	RouteName              string          `json:"routeName"`
	Source                 string          `json:"source"`
	DataverseUniqueName    string          `json:"dataverseUniqueName"`
	DisplayName            string          `json:"displayName,omitempty"`
	Description            string          `json:"description,omitempty"`
	RequiredPermission     string          `json:"requiredPermission,omitempty"`
	IsFunction             bool            `json:"isFunction"`
	ApiType                string          `json:"apiType,omitempty"`
	BindingType            string          `json:"bindingType"`
	BoundEntityLogicalName string          `json:"boundEntityLogicalName,omitempty"`
	BoundEntitySetName     string          `json:"boundEntitySetName,omitempty"`
	PublicInvoke           bool            `json:"publicInvoke"`
	Tiers                  []string        `json:"tiers"`
	Target                 json.RawMessage `json:"target,omitempty"`
	CallerParameters       json.RawMessage `json:"callerParameters,omitempty"`
	OwnershipCheck         json.RawMessage `json:"ownershipCheck,omitempty"`
	RequestParameters      json.RawMessage `json:"requestParameters,omitempty"`
	ResponseProperties     json.RawMessage `json:"responseProperties,omitempty"`
}

// CustomApiDefinitionsResponse is the response from GET /custom-api-definitions.
type CustomApiDefinitionsResponse struct {
	Definitions []CustomApiDefinition `json:"definitions"`
}

// CustomApiManagerResponse is the response from GET /custom-api-manager/{api}.
type CustomApiManagerResponse struct {
	Source string          `json:"source"`
	Draft  *DraftInfo      `json:"draft"`
	Schema json.RawMessage `json:"schema"`
}

// CustomApiSaveDraftResponse is the response from PUT /custom-api-manager/{api}.
type CustomApiSaveDraftResponse struct {
	Message string     `json:"message"`
	Draft   *DraftInfo `json:"draft"`
	// Warnings are the API's config-rule warnings, as for tables.
	Warnings []ConfigFinding `json:"warnings,omitempty"`
}

// CustomApiPublishRequest is the request body for POST /custom-api-manager/publish.
type CustomApiPublishRequest struct {
	Apis []string `json:"apis"`
}

// CustomApiPublishResponse is the response from POST /custom-api-manager/publish.
type CustomApiPublishResponse struct {
	Message   string       `json:"message"`
	Published []string     `json:"published"`
	Errors    []RouteError `json:"errors"`
}

// CustomApiRemoveRequest is the request body for POST /custom-api-manager/remove.
type CustomApiRemoveRequest struct {
	Apis []string `json:"apis"`
}

// CustomApiRemoveResponse is the response from POST /custom-api-manager/remove.
type CustomApiRemoveResponse struct {
	Message string       `json:"message"`
	Removed []string     `json:"removed"`
	Errors  []RouteError `json:"errors"`
}

// --- Permissions Types ---

// PublishDefaultsRequest is the request body for PUT /table-manager/defaults.
// It mirrors the shape of a scope's defaults.json.
type PublishDefaultsRequest struct {
	Permissions       map[string][]string `json:"permissions"`
	AllowSelfRegister bool                `json:"allowSelfRegister"`
	CompanyModel      *CompanyModel       `json:"companyModel,omitempty"`
	Join              *JoinConfig         `json:"join,omitempty"`
	// The contact column people sign in with. Empty is omitted, and the API
	// then uses emailaddress1.
	ContactEmailColumn string `json:"contactEmailColumn,omitempty"`
	// Extra OData conditions a contact must meet to count as the signed-in
	// person. Empty is omitted, and every active contact with the email counts.
	ContactFilters []string `json:"contactFilters,omitempty"`
	// The portal page an invite link opens, with {token} where the token
	// goes. Empty is omitted, and invites can't be sent.
	InviteURL string `json:"inviteUrl,omitempty"`
	// The portal page an invite batch's link opens, with {token} where the
	// batch's token goes. Empty is omitted, and batches can't be made.
	InviteBatchURL string `json:"inviteBatchUrl,omitempty"`
	// What the API writes to Dataverse when a person first signs in, visits,
	// registers, joins a company or is turned away (portal events), as the
	// JSON object the API takes. Nil is omitted, and nothing is written.
	Events json.RawMessage `json:"events,omitempty"`
}

// JoinConfig mirrors the API's per-scope self-serve join config. Omitted (nil)
// means registration just provisions an unlinked contact.
type JoinConfig struct {
	// Currently only "domain-list".
	Strategy string `json:"strategy"`
	// The account column listing the email domains allowed to join a company.
	DomainField string `json:"domainField,omitempty"`
	// When true, a caller whose domain matches no company is blocked from registering.
	RequireMatch bool `json:"requireMatch,omitempty"`
}

// CompanyModel mirrors the API's per-scope companyModel config. Omitted (nil)
// means the classic parent-account (multi-contact) model.
type CompanyModel struct {
	// "parent-account" or "associated-accounts".
	Strategy           string                   `json:"strategy"`
	AssociatedAccounts *AssociatedAccountsQuery `json:"associatedAccounts,omitempty"`
}

// AssociatedAccountsQuery describes how a single contact's linked accounts are
// resolved for the associated-accounts model. Supply relationship or fetchXml.
type AssociatedAccountsQuery struct {
	Relationship     string `json:"relationship,omitempty"`
	AccountIDField   string `json:"accountIdField,omitempty"`
	AccountNameField string `json:"accountNameField,omitempty"`
	FetchXML         string `json:"fetchXml,omitempty"`
}

// PublishDefaultsResponse is the response from PUT /table-manager/defaults.
type PublishDefaultsResponse struct {
	Message string `json:"message,omitempty"`
	// Things the API saved but thinks may not work as meant (portal events
	// that can write the odd duplicate row, say). Shown as warnings on apply.
	Warnings []string `json:"warnings,omitempty"`
}

// --- Scopes Types ---

// ScopesResponse is the response from GET /api/v2/_admin/scopes.
type ScopesResponse struct {
	Scopes []string `json:"scopes"`
	// ScopeAuth says where each scope's admin token must come from.
	ScopeAuth []ScopeAuth `json:"scopeAuth,omitempty"`
}

// ScopeAuth is one scope's admin sign-in, as GET /api/v2/_admin/scopes
// publishes it.
type ScopeAuth struct {
	Name string `json:"name"`
	// Authority is https://login.microsoftonline.com/<tenant>.
	Authority string `json:"authority"`
	// APIScope is the scope's Dataverse URL plus /.default.
	APIScope string `json:"apiScope"`
}
