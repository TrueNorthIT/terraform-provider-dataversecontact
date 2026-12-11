package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/TrueNorthIT/terraform-provider-dataversecontact/internal/client"
)

var _ resource.Resource = &PermissionsSyncResource{}

// PermissionsSyncResource defines the resource implementation.
type PermissionsSyncResource struct {
	client *client.Client
}

// PermissionsSyncResourceModel describes the resource data model.
type PermissionsSyncResourceModel struct {
	ID                 types.String       `tfsdk:"id"`
	Scope              types.String       `tfsdk:"scope"`
	Triggers           types.Map          `tfsdk:"triggers"`
	DefaultPermissions types.Map          `tfsdk:"default_permissions"`
	AllowSelfRegister  types.Bool         `tfsdk:"allow_self_register"`
	CompanyModel       *CompanyModelModel `tfsdk:"company_model"`
	Join               *JoinModel         `tfsdk:"join"`
	ContactEmailColumn types.String       `tfsdk:"contact_email_column"`
	ContactFilters     types.List         `tfsdk:"contact_filters"`
	InviteURL          types.String       `tfsdk:"invite_url"`
	InviteBatchURL     types.String       `tfsdk:"invite_batch_url"`
	EventsJSON         types.String       `tfsdk:"events_json"`
	PermissionCount    types.Int64        `tfsdk:"permission_count"`
}

// JoinModel is the Terraform representation of the scope's self-serve join config.
type JoinModel struct {
	Strategy     types.String `tfsdk:"strategy"`
	DomainField  types.String `tfsdk:"domain_field"`
	RequireMatch types.Bool   `tfsdk:"require_match"`
}

// CompanyModelModel is the Terraform representation of the scope's companyModel.
type CompanyModelModel struct {
	Strategy           types.String             `tfsdk:"strategy"`
	AssociatedAccounts *AssociatedAccountsModel `tfsdk:"associated_accounts"`
}

// AssociatedAccountsModel describes how a single contact's linked accounts resolve.
type AssociatedAccountsModel struct {
	Relationship     types.String `tfsdk:"relationship"`
	AccountIDField   types.String `tfsdk:"account_id_field"`
	AccountNameField types.String `tfsdk:"account_name_field"`
	FetchXML         types.String `tfsdk:"fetch_xml"`
}

func NewPermissionsSyncResource() resource.Resource {
	return &PermissionsSyncResource{}
}

func (r *PermissionsSyncResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permissions_sync"
}

func (r *PermissionsSyncResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Publishes a scope's baseline permissions (its defaults.json) to the API via " +
			"PUT /api/v2/_admin/{scope}/table-manager/defaults. " +
			"Every scope needs exactly one of these: a scope with no published defaults grants nothing, " +
			"and every route answers `403 Missing required permission` — including reads. " +
			"Use depends_on to ensure all tables are published before syncing. " +
			"Use triggers to force a re-publish when table definitions change.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Resource identifier (scope name).",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"scope": schema.StringAttribute{
				Description: "The scope to publish permissions for.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"triggers": schema.MapAttribute{
				Description: "A map of trigger values. When any value changes, permissions are re-published. " +
					"Use this to trigger a re-publish when table schemas change.",
				Optional:    true,
				ElementType: types.StringType,
			},
			"default_permissions": schema.MapAttribute{
				Description: "The baseline permissions granted to every authenticated contact, keyed by route name. " +
					"Each value is the list of permission tokens for that route (e.g. [\"team\", \"write\", \"create\"]). " +
					"Known tokens: the read tiers \"me\" (rows reachable from the caller's own contact via the " +
					"table's contact join), \"team\" and \"all\" (every row), plus \"write\" (update within the " +
					"granted read tier), \"write:all\" and \"create\". " +
					"A table's documents.permission is a key here too: its read tiers list the documents " +
					"(e.g. casedocuments = [\"me\"]), and \"create\" uploads them where the documents block has " +
					"an upload block (casedocuments = [\"me\", \"create\"]). " +
					"Published as the `permissions` object of the scope's defaults.json.",
				Optional:    true,
				ElementType: types.ListType{ElemType: types.StringType},
			},
			"allow_self_register": schema.BoolAttribute{
				Description: "Whether contacts may self-register for this scope. Published as `allowSelfRegister` " +
					"in the scope's defaults.json. Defaults to false.",
				Optional: true,
			},
			"company_model": schema.SingleNestedAttribute{
				Description: "How this scope resolves a person to the companies they may act as. " +
					"Omit for the classic parent-account (multi-contact) model. Published as " +
					"`companyModel` in the scope's defaults.json.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"strategy": schema.StringAttribute{
						Description: "\"parent-account\" (one Dataverse contact per company) or " +
							"\"associated-accounts\" (one contact linked to several companies).",
						Required: true,
						Validators: []validator.String{
							stringvalidator.OneOf("parent-account", "associated-accounts"),
						},
					},
					"associated_accounts": schema.SingleNestedAttribute{
						Description: "Required when strategy is \"associated-accounts\": how the single " +
							"contact's linked accounts resolve. Supply a relationship or fetch_xml.",
						Optional: true,
						Attributes: map[string]schema.Attribute{
							"relationship": schema.StringAttribute{
								Description: "N:N relationship / collection-nav on contact yielding the linked account rows.",
								Optional:    true,
								Validators: []validator.String{
									stringvalidator.AtLeastOneOf(
										path.MatchRelative().AtParent().AtName("fetch_xml"),
									),
								},
							},
							"account_id_field": schema.StringAttribute{
								Description: "Account primary-key attribute to read. Defaults to accountid.",
								Optional:    true,
							},
							"account_name_field": schema.StringAttribute{
								Description: "Account display-name attribute to read. Defaults to name.",
								Optional:    true,
							},
							"fetch_xml": schema.StringAttribute{
								Description: "Raw FetchXML returning linked account rows (supports {{contactid}}). " +
									"Takes precedence over relationship.",
								Optional: true,
							},
						},
					},
				},
			},
			"join": schema.SingleNestedAttribute{
				Description: "How a signed-in caller with no Dataverse contact yet may self-join companies. " +
					"Omit to just provision an unlinked contact for an officer to link. Published as " +
					"`join` in the scope's defaults.json.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"strategy": schema.StringAttribute{
						Description: "Join strategy. Currently only \"domain-list\" — match the caller's verified " +
							"email domain against a per-company account field.",
						Required: true,
						Validators: []validator.String{
							stringvalidator.OneOf("domain-list"),
						},
					},
					"domain_field": schema.StringAttribute{
						Description: "For \"domain-list\": the account column listing the email domains allowed to " +
							"join that company (space/comma/semicolon separated), e.g. \"new_portaldomains\". " +
							"A company lists its own domain(s) plus any staff domain.",
						Required: true,
					},
					"require_match": schema.BoolAttribute{
						Description: "When true, a caller whose email domain matches no company is blocked from " +
							"registering (rather than getting an unlinked contact). Defaults to false.",
						Optional: true,
					},
				},
			},
			"contact_email_column": schema.StringAttribute{
				Description: "The contact column holding the address people sign in with, as a logical name " +
					"(e.g. \"emailaddress2\" or \"cr123_portalemail\"). A signed-in caller's verified email is " +
					"matched against it, self-registration writes the address there, and no update through the " +
					"API can change it. Omit to use the API's default: its CONTACT_EMAIL_COLUMN setting, else " +
					"\"emailaddress1\". The column must exist on the contact " +
					"table, and existing contacts need their address in it before you switch. Published as " +
					"`contactEmailColumn` in the scope's defaults.json.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[a-z][a-z0-9_]*$`),
						"must be a contact column's logical name: lowercase letters, digits and underscores, e.g. \"emailaddress2\"",
					),
				},
			},
			"invite_url": schema.StringAttribute{
				Description: "The portal page an invite link opens, with {token} where the invite's token goes, " +
					"e.g. \"https://portal.example.gov.uk/invite#token={token}\". Put the token in the fragment " +
					"(after #), so it never reaches the portal's server logs, a Referer header or analytics. " +
					"Needed before anyone can send an invite in this scope (tables opt in with invites and " +
					"documents.upload.invites). Must be https. Published as `inviteUrl` in the scope's " +
					"defaults.json. Needs Contact API 1.37.0 or later.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(500),
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^https://[^/?#\s]+.*\{token\}`),
						"must be an https URL with {token} where the invite's token goes, e.g. \"https://portal.example.gov.uk/invite#token={token}\"",
					),
				},
			},
			"invite_batch_url": schema.StringAttribute{
				Description: "The portal page an invite batch's link opens (one link that asks one person for " +
					"several things, up to 10 steps, each done once), with {token} where the batch's token goes, " +
					"e.g. \"https://portal.example.gov.uk/invite#batch={token}\". It can be the same page as " +
					"invite_url, told apart by the fragment's key. Put the token in the fragment (after #), as for " +
					"invite_url. Needed before anyone can send an invite batch in this scope: until it's set, the " +
					"Dataverse batch actions refuse to make a batch, and the API's batch endpoints return the token " +
					"without a link. Must be https. Published as `inviteBatchUrl` in the scope's defaults.json. " +
					"Needs Contact API 1.49.0 or later.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(500),
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^https://[^/?#\s]+.*\{token\}`),
						"must be an https URL with {token} where the batch's token goes, e.g. \"https://portal.example.gov.uk/invite#batch={token}\"",
					),
				},
			},
			"contact_filters": schema.ListAttribute{
				Description: "Extra OData conditions a contact must meet to count as the signed-in person, " +
					"all of which must hold — written like a table's filters, e.g. [\"cpa_portaluser eq true\"]. " +
					"A contact with the signed-in email that fails them is \"not enabled\": every call answers " +
					"403 with code \"contact_not_enabled\", and self-registration won't create a second contact " +
					"to get round it. The API runs them against the scope's contacts before saving, so one " +
					"Dataverse can't run fails the apply. Omit to let every active contact with the email sign in. " +
					"Published as `contactFilters` in the scope's defaults.json.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.List{
					listvalidator.SizeAtMost(10),
					listvalidator.ValueStringsAre(
						stringvalidator.LengthBetween(1, 500),
						stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be blank"),
					),
				},
			},
			"events_json": schema.StringAttribute{
				Description: "What the API writes to Dataverse when something happens to a person that only it sees " +
					"(portal events), as a JSON object, usually jsonencode({...}). Keyed by event: firstSignIn, visit " +
					"(at most once per atMostEvery, default \"8h\"), registered, joinedCompany (self-registration under " +
					"a company) and signInRefused (a deactivated or not-enabled contact turned away). Each event takes " +
					"setColumns (on the contact), setAccountColumns (on the company), createRow ({ table, columns }: a " +
					"row each time) and upsertRow ({ table, key, columns, onCreate }: a row found by key, created the " +
					"first time; no alternate key needed). Values are literals or the event's own: \"{now}\", " +
					"\"{contact}\", \"{account}\", \"{email}\", \"{externalId}\", \"{issuer}\", \"{scope}\", " +
					"\"{channel}\", \"{event}\", \"{reason}\", \"{correlationId}\". A lookup can also name a fixed " +
					"row, by its id or, from Contact API 2.11.0, by an alternate key of the table it points at: " +
					"{ key = { new_name = \"Entra External ID\" } }, which is the same in every environment where a " +
					"GUID isn't (the table needs an Active alternate key on exactly those columns, and the row must " +
					"exist, or the apply fails). The API checks the tables and " +
					"columns against the scope's Dataverse before saving, so one that doesn't exist or doesn't take " +
					"its value fails the apply, and so does any column that decides who signs in; its warnings show " +
					"on the apply. Omit to write nothing. Published as `events` in the scope's defaults.json. Needs " +
					"Contact API 1.64.0 or later.",
				Optional: true,
				Validators: []validator.String{
					ValidJSONObject(),
				},
			},
			"permission_count": schema.Int64Attribute{
				Description: "The number of routes with published baseline permissions.",
				Computed:    true,
			},
		},
	}
}

func (r *PermissionsSyncResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

// buildPermissions converts the default_permissions map attribute into the
// map[string][]string shape expected by the API.
func buildPermissions(ctx context.Context, m types.Map) (map[string][]string, error) {
	permissions := map[string][]string{}
	if m.IsNull() || m.IsUnknown() {
		return permissions, nil
	}
	var raw map[string][]string
	diags := m.ElementsAs(ctx, &raw, false)
	if diags.HasError() {
		return nil, fmt.Errorf("failed to parse default_permissions")
	}
	for k, v := range raw {
		if v == nil {
			v = []string{}
		}
		permissions[k] = v
	}
	return permissions, nil
}

// buildCompanyModel converts the company_model attribute into the client shape,
// or nil for the classic parent-account model (attribute omitted).
func buildCompanyModel(m *CompanyModelModel) *client.CompanyModel {
	if m == nil {
		return nil
	}
	cm := &client.CompanyModel{Strategy: m.Strategy.ValueString()}
	if m.AssociatedAccounts != nil {
		cm.AssociatedAccounts = &client.AssociatedAccountsQuery{
			Relationship:     m.AssociatedAccounts.Relationship.ValueString(),
			AccountIDField:   m.AssociatedAccounts.AccountIDField.ValueString(),
			AccountNameField: m.AssociatedAccounts.AccountNameField.ValueString(),
			FetchXML:         m.AssociatedAccounts.FetchXML.ValueString(),
		}
	}
	return cm
}

// buildJoin converts the join attribute into the client shape, or nil when the
// scope declares no self-serve join strategy (attribute omitted).
func buildJoin(m *JoinModel) *client.JoinConfig {
	if m == nil {
		return nil
	}
	return &client.JoinConfig{
		Strategy:     m.Strategy.ValueString(),
		DomainField:  m.DomainField.ValueString(),
		RequireMatch: m.RequireMatch.ValueBool(),
	}
}

func (r *PermissionsSyncResource) publish(ctx context.Context, plan *PermissionsSyncResourceModel, resp *diagnosticsSink) {
	scope := plan.Scope.ValueString()

	permissions, err := buildPermissions(ctx, plan.DefaultPermissions)
	if err != nil {
		resp.AddError("Invalid default_permissions", err.Error())
		return
	}

	allowSelfRegister := plan.AllowSelfRegister.ValueBool()
	companyModel := buildCompanyModel(plan.CompanyModel)
	join := buildJoin(plan.Join)
	contactEmailColumn := plan.ContactEmailColumn.ValueString()
	var contactFilters []string
	if !plan.ContactFilters.IsNull() && !plan.ContactFilters.IsUnknown() {
		if diags := plan.ContactFilters.ElementsAs(ctx, &contactFilters, false); diags.HasError() {
			resp.AddError("Invalid contact_filters", "contact_filters must be a list of strings")
			return
		}
	}
	events, err := buildEvents(plan.EventsJSON)
	if err != nil {
		resp.AddError("Invalid events_json", err.Error())
		return
	}

	tflog.Info(ctx, "Publishing scope default permissions", map[string]interface{}{
		"scope":                scope,
		"routes":               len(permissions),
		"allow_self_register":  allowSelfRegister,
		"company_model":        companyModel != nil,
		"join":                 join != nil,
		"contact_email_column": contactEmailColumn,
		"contact_filters":      len(contactFilters),
		"invite_url":           plan.InviteURL.ValueString() != "",
		"invite_batch_url":     plan.InviteBatchURL.ValueString() != "",
		"events":               events != nil,
	})

	published, err := r.client.PublishDefaults(ctx, scope, permissions, allowSelfRegister, companyModel, join, contactEmailColumn, contactFilters, plan.InviteURL.ValueString(), plan.InviteBatchURL.ValueString(), events)
	if err != nil {
		resp.AddError("Failed to publish permissions", err.Error())
		return
	}
	if published != nil {
		for _, warning := range published.Warnings {
			resp.AddWarning("Contact API warning", warning)
		}
	}

	plan.ID = types.StringValue(scope)
	plan.PermissionCount = types.Int64Value(int64(len(permissions)))
}

// buildEvents turns the events_json attribute into the raw JSON object the API
// takes, or nil when it is unset (nothing is sent, so nothing is written).
func buildEvents(v types.String) (json.RawMessage, error) {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil, nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(v.ValueString()), &obj); err != nil {
		return nil, fmt.Errorf("events_json must be a JSON object, e.g. jsonencode({ firstSignIn = { setColumns = { new_portaluser = true } } }): %s", err)
	}
	return json.RawMessage(v.ValueString()), nil
}

// diagnosticsSink is a tiny abstraction so Create/Update can share publish logic.
type diagnosticsSink struct {
	addError   func(summary, detail string)
	addWarning func(summary, detail string)
}

func (d *diagnosticsSink) AddError(summary, detail string) {
	d.addError(summary, detail)
}

func (d *diagnosticsSink) AddWarning(summary, detail string) {
	if d.addWarning != nil {
		d.addWarning(summary, detail)
	}
}

func (r *PermissionsSyncResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan PermissionsSyncResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.publish(ctx, &plan, &diagnosticsSink{addError: resp.Diagnostics.AddError, addWarning: resp.Diagnostics.AddWarning})
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PermissionsSyncResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PermissionsSyncResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Publishing defaults is a one-shot operation — state is preserved as-is.
	// Defaults are re-published on the next apply when triggers or the
	// default_permissions map change.
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *PermissionsSyncResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan PermissionsSyncResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.publish(ctx, &plan, &diagnosticsSink{addError: resp.Diagnostics.AddError, addWarning: resp.Diagnostics.AddWarning})
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PermissionsSyncResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// Publishing defaults has no server-side resource to delete.
	// Published permissions persist after Terraform destroy.
	tflog.Info(ctx, "Permissions sync resource removed from state (published defaults are not deleted)")
}
