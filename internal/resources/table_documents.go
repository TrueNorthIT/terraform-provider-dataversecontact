package resources

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SharePoint documents on a table's rows (`documents` on the API's schema
// hint, Contact API 1.34.0; `documents.upload`, 1.35.0). The checks here are
// the ones the API's build makes (server/config/scopes/documents.ts). The API's
// save does not run them for documents, and a hint that fails them is
// published anyway, then left out of the scope when the registry builds: the
// whole route disappears. So they are made at plan time.

// DocumentsModel lists the SharePoint documents in each row's folder.
// SingleNestedBlock, like polymorphic_lookup: nil when the block is absent.
// Its attributes are all Optional (a SingleNestedBlock's Required attributes
// error even when the block is left out), so ValidateConfig requires
// permission.
type DocumentsModel struct {
	Permission types.String          `tfsdk:"permission"`
	Folder     types.String          `tfsdk:"folder"`
	Columns    types.Map             `tfsdk:"columns"`
	Filters    types.List            `tfsdk:"filters"`
	Upload     *DocumentsUploadModel `tfsdk:"upload"`
}

// DocumentsUploadModel lets callers upload into a row's folder. A nested
// SingleNestedBlock: nil when the block is absent, which is what allows no
// uploads. Every attribute is optional, so `upload {}` is a real config: upload
// with the API's defaults.
type DocumentsUploadModel struct {
	MaxBytes      types.Int64                  `tfsdk:"max_bytes"`
	Extensions    types.List                   `tfsdk:"extensions"`
	Columns       types.Map                    `tfsdk:"columns"`
	Invites       types.Bool                   `tfsdk:"invites"`
	Libraries     types.List                   `tfsdk:"libraries"`
	InviteLibrary types.String                 `tfsdk:"invite_library"`
	Allowed       *DocumentsUploadAllowedModel `tfsdk:"allowed"`
}

// DocumentsUploadAllowedModel is `upload.allowed` (Contact API 1.58.0, #589):
// the libraries and folders an upload may go to, as names or * patterns. A
// nested attribute, so nil when unset.
type DocumentsUploadAllowedModel struct {
	Library types.List `tfsdk:"library"`
	Folder  types.List `tfsdk:"folder"`
}

// DocumentsJSON is the hint's `documents` key.
type DocumentsJSON struct {
	Permission string               `json:"permission"`
	Folder     string               `json:"folder,omitempty"`
	Columns    *DocumentColumnsJSON `json:"columns,omitempty"`
	Filters    []string             `json:"filters,omitempty"`
	Upload     *DocumentsUploadJSON `json:"upload,omitempty"`
}

// DocumentsUploadJSON is `documents.upload`. Absent means no uploads; `{}`
// means uploads with the API's defaults. Columns holds each fixed value as
// sent or read: the provider writes it typed by the column's declared type,
// and the API also accepts (and keeps) strings.
type DocumentsUploadJSON struct {
	MaxBytes      *int64                      `json:"maxBytes,omitempty"`
	Extensions    []string                    `json:"extensions,omitempty"`
	Columns       map[string]json.RawMessage  `json:"columns,omitempty"`
	Invites       *bool                       `json:"invites,omitempty"`
	Libraries     []string                    `json:"libraries,omitempty"`
	InviteLibrary *string                     `json:"inviteLibrary,omitempty"`
	Allowed       *DocumentsUploadAllowedJSON `json:"allowed,omitempty"`
}

// DocumentsUploadAllowedJSON is `documents.upload.allowed`.
type DocumentsUploadAllowedJSON struct {
	Library []string `json:"library,omitempty"`
	Folder  []string `json:"folder,omitempty"`
}

// DocumentColumnsJSON is `documents.columns`. The provider always writes the
// map form (column name → type). The API also accepts a plain list of names,
// typed from their values, so a hint written elsewhere may come back as one;
// Names holds it.
type DocumentColumnsJSON struct {
	Types map[string]string
	Names []string
}

func (c DocumentColumnsJSON) MarshalJSON() ([]byte, error) {
	return json.Marshal(c.Types)
}

func (c *DocumentColumnsJSON) UnmarshalJSON(b []byte) error {
	if trimmed := bytes.TrimSpace(b); len(trimmed) > 0 && trimmed[0] == '[' {
		return json.Unmarshal(b, &c.Names)
	}
	return json.Unmarshal(b, &c.Types)
}

var (
	// documentsPermissionPattern is a permission subject: the shape of a route name.
	documentsPermissionPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	// documentColumnPattern is a SharePoint internal column name (e.g. "IsPublic", "Doc_x0020_Type").
	documentColumnPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// inListPattern is "in (...)" after a filter's field: the list, brackets included.
	inListPattern = regexp.MustCompile(`(?is)^in\s*(\(.*)$`)
	// folderSegmentPattern is one folder name, without characters SharePoint refuses.
	folderSegmentPattern = regexp.MustCompile(`^[^"*:<>?/\\|#%]+$`)
)

// documentBuiltInFields are the fields every listed document carries, by type.
var documentBuiltInFields = map[string]string{
	"id":         "string",
	"name":       "string",
	"folder":     "string",
	"library":    "string",
	"isFolder":   "boolean",
	"mimeType":   "string",
	"size":       "number",
	"createdon":  "datetime",
	"modifiedon": "datetime",
}

var documentColumnTypes = []string{"string", "number", "datetime", "boolean"}

// documentFilterOperators are the API's filter operators by field type. `in`
// (one of a bracketed list, Contact API 2.9.0) isn't offered on folder, which
// the API compares as a path.
var documentFilterOperators = map[string][]string{
	"string":   {"eq", "ne", "contains", "startswith", "endswith", "in"},
	"number":   {"eq", "ne", "gt", "ge", "lt", "le", "in"},
	"datetime": {"eq", "ne", "gt", "ge", "lt", "le"},
	"boolean":  {"eq", "ne"},
}

var allFilterOperators = []string{"eq", "ne", "gt", "ge", "lt", "le", "contains", "startswith", "endswith", "in"}

const (
	maxDocumentColumns = 30
	maxDocumentFilters = 10

	// documentUploadCap is the API's default DOCUMENT_UPLOAD_MAX_BYTES (25 MiB).
	// A route's max_bytes never lifts an upload above the deployment's cap, so
	// a larger value only takes effect where the deployment raised it.
	documentUploadCap = 26214400
)

var (
	// documentExtensionPattern is a file extension as the API's allowlist
	// holds it: lower case, no dot.
	documentExtensionPattern = regexp.MustCompile(`^[a-z0-9]+$`)
	// jsonNumberPattern is a JSON number, which is how a number column's fixed
	// value is sent.
	jsonNumberPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// documentExecutableExtensions are never allowed for upload, even if listed.
var documentExecutableExtensions = []string{"exe", "bat", "cmd", "com", "js", "msi", "ps1", "scr", "vbs", "sh", "dll"}

func documentsBlock() schema.SingleNestedBlock {
	builtIns := make([]string, 0, len(documentBuiltInFields))
	for name := range documentBuiltInFields {
		builtIns = append(builtIns, name)
	}
	sort.Strings(builtIns)
	// Names a column can't have: the built-in fields, folder and library among
	// them (where a document is, and where an upload goes).
	reserved := builtIns

	return schema.SingleNestedBlock{
		Description: "SharePoint documents in each row's folder. Dataverse's SharePoint integration keeps a " +
			"folder per row; with this, GET /{tier}/{route}/{id}/documents lists what is in it (one folder " +
			"level, read through Microsoft Graph). The row is checked with this table's own scoping first. " +
			"Listing needs the documents permission at that tier, not this table's: grant it in " +
			"dataversecontact_permissions_sync.default_permissions under the same name (e.g. " +
			"casedocuments = [\"me\"]). Each document carries id, name, folder, library (its library's URL name, " +
			"Contact API 1.48.0 or later), isFolder, mimeType, size, createdon and modifiedon, plus the columns " +
			"declared here. Switch document management on for the " +
			"table in Dataverse, and grant the API's service principal Sites.Selected with Read on the site. " +
			"Add an upload block to let callers upload files too. " +
			"Needs Contact API 1.34.0 or later: an older API keeps the key without an error but serves no documents.",
		Attributes: map[string]schema.Attribute{
			"permission": schema.StringAttribute{
				Description: "Required in the block. Permission subject that lists the documents (e.g. " +
					"\"casedocuments\"): casedocuments, casedocuments:team and casedocuments:all per tier. " +
					"Its read grants list the documents; with an upload block, its create grants " +
					"(casedocuments:create, :create:team, :create:all) upload them.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(documentsPermissionPattern,
						"must be a permission name like a route name (lowercase letters, digits, _ and -, e.g. \"casedocuments\")"),
				},
			},
			"folder": schema.StringAttribute{
				Description: "Sub-folder of each row's folder to serve instead (e.g. \"Public\" or \"Public/2026\"). " +
					"Leave it out to serve the row's folder itself.",
				Optional:   true,
				Validators: []validator.String{documentFolderValidator{}},
			},
			"columns": schema.MapAttribute{
				Description: "SharePoint library columns to return and allow filtering on: internal name " +
					"(e.g. \"ShowOnPortal\", \"Doc_x0020_Type\") to type, one of \"string\", \"number\", " +
					"\"datetime\" or \"boolean\". At most 30.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Map{
					mapvalidator.SizeBetween(1, maxDocumentColumns),
					mapvalidator.KeysAre(
						stringvalidator.RegexMatches(documentColumnPattern,
							"must be a SharePoint column internal name (letters, digits and underscores, e.g. \"ShowOnPortal\")"),
						stringvalidator.NoneOf(reserved...),
					),
					mapvalidator.ValueStringsAre(stringvalidator.OneOf(documentColumnTypes...)),
				},
			},
			"filters": schema.ListAttribute{
				Description: "Restrictions applied to every listing, in the API's filter syntax: one " +
					"\"field operator value\" per entry (e.g. \"ShowOnPortal eq true\"), all ANDed, naming only " +
					"document fields and declared columns. Not OData: no and/or, no functions. \"field in ('a','b')\" " +
					"matches any of a list of up to 25 values (text and number fields, not folder; Contact API 2.9.0 " +
					"or later). A caller's own filters narrow them and never widen them. At most 10.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
				},
			},
		},
		Blocks: map[string]schema.Block{
			"upload": documentsUploadBlock(),
		},
	}
}

func documentsUploadBlock() schema.SingleNestedBlock {
	return schema.SingleNestedBlock{
		Description: "Lets callers upload a file into a row's folder, in three steps: POST " +
			"/{tier}/{route}/{id}/documents/uploads with the file's name, size and type returns a short-lived " +
			"upload URL; the caller PUTs the bytes to it; POST .../documents/uploads/{uploadId}/complete files " +
			"them in SharePoint. Leave the block out to allow no uploads; upload {} allows them with the API's " +
			"defaults. Uploading needs create on the documents permission at that tier, granted in " +
			"dataversecontact_permissions_sync.default_permissions (e.g. casedocuments = [\"me\", \"create\"]); " +
			"create doesn't imply listing. The row is checked with this table's own scoping first. A file never " +
			"overwrites another (SharePoint renames a clash), and a row with no folder yet gets one. Grant the " +
			"API's service principal Sites.Selected with Write on the site, and its Dataverse app user Create on " +
			"Document Location. The upload URL is in the API's downloads storage, as for file downloads, and the " +
			"storage account needs a CORS rule allowing PUT from the portal. Needs Contact API 1.35.0 or later: " +
			"an older API keeps the key without an error but accepts no uploads.",
		Attributes: map[string]schema.Attribute{
			"max_bytes": schema.Int64Attribute{
				Description: "Largest file accepted, in bytes. Leave it out for 10485760 (10 MiB). Uploads are " +
					"also capped by the deployment's DOCUMENT_UPLOAD_MAX_BYTES (26214400 = 25 MiB by default), " +
					"so a larger value only applies where the deployment raised that.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"extensions": schema.ListAttribute{
				Description: "File extensions accepted, lower case without the dot (e.g. [\"pdf\", \"png\", \"jpg\"]), " +
					"matched case-insensitively. Leave it out for the API's default list: pdf, png, jpg, jpeg, gif, " +
					"webp, heic, txt, rtf, doc, docx, xls, xlsx, csv, odt, ods. Executable types (exe, bat, cmd, com, " +
					"js, msi, ps1, scr, vbs, sh, dll) are never accepted.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(documentExtensionValidator{}),
				},
			},
			"columns": schema.MapAttribute{
				Description: "SharePoint column values set on every uploaded file, e.g. { ShowOnPortal = \"true\" } so " +
					"an upload passes filters = [\"ShowOnPortal eq true\"]. Each column must be declared in " +
					"documents.columns, with its value written as a string that suits the declared type: \"true\" or " +
					"\"false\" for boolean, a number such as \"4\" for number; the provider sends each as its type. " +
					"Callers can't set or override them, and if they can't be set the upload is undone. Two more fields " +
					"say where every upload goes, as fixed values like any other (Contact API 1.48.0 or later): folder, " +
					"a folder below the row's folder (e.g. folder = \"Evidence/Photos\"; a caller or invite can't then " +
					"choose one), and library, a library's URL name (e.g. library = \"Evidence\"): the row's folder in " +
					"that library, made the way Dataverse makes one if the row has none. That library needs the other " +
					"fixed columns too.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
				},
			},
			"invites": schema.BoolAttribute{
				Description: "Let an officer send a one-time invite link to upload one document to a row, for " +
					"someone with no account (the invite tier: POST /invite/{route}/{id}/documents/uploads, then " +
					".../{uploadId}/complete). Sending one from the API needs invite and create on the documents " +
					"permission at that tier (e.g. casedocuments = [\"invite\", \"create\"]); officers can also send " +
					"them from the Portal Access app. Set the scope's invite_url on dataversecontact_permissions_sync " +
					"so links point at the portal. Needs Contact API 1.37.0 or later.",
				Optional: true,
			},
			"libraries": schema.ListAttribute{
				Description: "The libraries an upload invite may send its file to, by URL name (e.g. [\"Evidence\", " +
					"\"Archive\"]): the values its preset library may take, as a choice column's options are. Each needs " +
					"the fixed columns, or uploads to it fail. Not with a library fixed in columns, which every upload " +
					"goes to. " + documentPlacementVersion,
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(documentLibraryValidator{}),
				},
			},
			"allowed": schema.SingleNestedAttribute{
				Description: "Where an upload may go, as names or patterns where * is any characters (case ignored). " +
					"library: the libraries, of those the row already has a folder in, an upload may use. An upload " +
					"that names no library (a signed-in one) goes to the row's one folder in a matching library, not its " +
					"first: none is a 409 upload_library_not_found, several a 409 upload_library_ambiguous, both before " +
					"any bytes are sent. A folder is made only when library is one exact name. An upload invite's preset " +
					"library must match and the row must have a folder there. Not with libraries, or a library fixed in " +
					"columns. folder: the folders (below the row's) a caller or invite may put a file in; \"\" is the top. " +
					"Not with a folder fixed in columns. " + writeRulesVersion,
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"library": schema.ListAttribute{
						Description: "Library URL names or patterns, e.g. [\"*-Shared-*\"].",
						Optional:    true,
						ElementType: types.StringType,
						Validators: []validator.List{
							listvalidator.SizeAtLeast(1),
							listvalidator.UniqueValues(),
							listvalidator.ValueStringsAre(allowedLibraryValidator{}),
						},
					},
					"folder": schema.ListAttribute{
						Description: "Folder paths or patterns below the row's folder, e.g. [\"\", \"Photos*\"] (\"\" is the top).",
						Optional:    true,
						ElementType: types.StringType,
						Validators: []validator.List{
							listvalidator.SizeAtLeast(1),
							listvalidator.UniqueValues(),
							listvalidator.ValueStringsAre(allowedFolderValidator{}),
						},
					},
				},
			},
			"invite_library": schema.StringAttribute{
				Description: "\"row\": an upload invite's preset library may be any library the row already has a " +
					"folder in, instead of one listed in libraries. No folder is made for it. Not with libraries, or " +
					"with a library fixed in columns. Needs Contact API 1.50.0 or later: an older API refuses the key, " +
					"and the table drops out of the scope.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.OneOf("row"),
				},
			},
		},
	}
}

// documentPlacementVersion: upload.libraries, and folder and library as fixed
// upload values, arrived together; an older API's build refuses them.
const documentPlacementVersion = "Needs Contact API 1.48.0 or later: an older API refuses the key, and the table drops " +
	"out of the scope."

// documentLibraryValidator mirrors the API's libraryName: one name, as a
// library's web address holds it.
type documentLibraryValidator struct{}

func (documentLibraryValidator) Description(context.Context) string {
	return "must be a library's URL name"
}

func (v documentLibraryValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (documentLibraryValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if problem := documentLibraryProblem(req.ConfigValue.ValueString()); problem != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid upload library", problem)
	}
}

func documentLibraryProblem(library string) string {
	if library == "" || strings.TrimSpace(library) != library || len(library) > 128 ||
		library == "." || library == ".." || !folderSegmentPattern.MatchString(library) {
		return fmt.Sprintf("%q isn't a library's URL name: write the one name in its web address (e.g. \"Evidence\"), "+
			"without / and without any of \" * : < > ? \\ | # %%.", library)
	}
	return ""
}

// documentExtensionValidator: an extension the API's allowlist can hold, and
// never one it refuses outright.
type documentExtensionValidator struct{}

func (documentExtensionValidator) Description(context.Context) string {
	return "must be a file extension in lower case, without the dot, and not an executable type"
}

func (v documentExtensionValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (documentExtensionValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if problem := documentExtensionProblem(req.ConfigValue.ValueString()); problem != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid upload extension", problem)
	}
}

func documentExtensionProblem(ext string) string {
	if !documentExtensionPattern.MatchString(ext) {
		return fmt.Sprintf("%q: write a file extension in lower case, without the dot (e.g. \"pdf\").", ext)
	}
	if contains(documentExecutableExtensions, ext) {
		return fmt.Sprintf("%q is an executable type, which the API never accepts for upload (%s).",
			ext, strings.Join(documentExecutableExtensions, ", "))
	}
	return ""
}

// documentFolderValidator mirrors the API's folderSegments: below the row's
// folder, never "." or "..", no characters SharePoint refuses.
type documentFolderValidator struct{}

func (documentFolderValidator) Description(context.Context) string {
	return "must be a folder path below the row's folder"
}

func (v documentFolderValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (documentFolderValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if problem := documentFolderProblem(req.ConfigValue.ValueString()); problem != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid documents folder", problem)
	}
}

func documentFolderProblem(folder string) string {
	trimmed := strings.Trim(strings.TrimSpace(folder), "/")
	if trimmed == "" {
		// The API reads this as the row's own folder. Sent as written it would
		// read back as unset, so ask for the equivalent that round-trips.
		return fmt.Sprintf("%q is the row's own folder: leave folder out to serve it.", folder)
	}
	for _, segment := range strings.Split(trimmed, "/") {
		if strings.TrimSpace(segment) != segment || segment == "." || segment == ".." || !folderSegmentPattern.MatchString(segment) {
			return fmt.Sprintf("%q is not a folder path below the row's folder: use folder names separated "+
				"by /, without . or .. and without any of \" * : < > ? \\ | # %%.", folder)
		}
	}
	return ""
}

// validateDocuments is the part of ValidateConfig for the documents block:
// permission present, every filter parses and names a field of the type its
// operator needs, and upload's fixed columns are declared (see
// validateDocumentsUpload).
func validateDocuments(d *DocumentsModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if d == nil {
		return diags
	}
	root := path.Root("documents")
	if d.Permission.IsNull() {
		diags.AddAttributeError(root.AtName("permission"), "Incomplete documents block",
			"A documents block needs permission: the name the documents are listed under, granted in "+
				"dataversecontact_permissions_sync.default_permissions (e.g. permission = \"casedocuments\" "+
				"and casedocuments = [\"me\"]).")
	}
	diags.Append(validateDocumentsUpload(d)...)

	if d.Filters.IsNull() || d.Filters.IsUnknown() {
		return diags
	}
	// Until the columns are known, a filter on one can't be checked.
	columnsKnown := !d.Columns.IsUnknown()
	fieldTypes := make(map[string]string, len(documentBuiltInFields))
	for name, typ := range documentBuiltInFields {
		fieldTypes[name] = typ
	}
	if columnsKnown {
		for name, v := range d.Columns.Elements() {
			typ := "" // unknown: the operator can't be checked yet
			if s, ok := v.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
				typ = s.ValueString()
			}
			fieldTypes[name] = typ
		}
	}

	distinct := map[string]bool{}
	for i, v := range d.Filters.Elements() {
		s, ok := v.(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			continue
		}
		entry := strings.TrimSpace(s.ValueString())
		if entry == "" {
			continue // the API skips an empty entry
		}
		distinct[entry] = true
		at := root.AtName("filters").AtListIndex(i)
		field, operator, problem := parseDocumentFilter(entry)
		if problem != "" {
			diags.AddAttributeError(at, "Invalid documents filter", problem)
			continue
		}
		if !columnsKnown {
			continue
		}
		typ, known := fieldTypes[field]
		switch {
		case !known:
			diags.AddAttributeError(at, "Invalid documents filter",
				fmt.Sprintf("%q isn't a document field: declare the column in documents.columns, or use one of "+
					"id, name, folder, library, isFolder, mimeType, size, createdon, modifiedon.", field))
		case operator == "in" && field == "folder":
			diags.AddAttributeError(at, "Invalid documents filter",
				fmt.Sprintf("'in' doesn't apply to folder; use eq, ne, contains, startswith or endswith (%q).", entry))
		case typ != "" && !contains(documentFilterOperators[typ], operator):
			diags.AddAttributeError(at, "Invalid documents filter",
				fmt.Sprintf("'%s' doesn't apply to %s field %q; use %s.", operator, typ, field,
					strings.Join(documentFilterOperators[typ], ", ")))
		}
	}
	if len(distinct) > maxDocumentFilters {
		diags.AddAttributeError(root.AtName("filters"), "Invalid documents filter",
			fmt.Sprintf("Too many filters (max %d).", maxDocumentFilters))
	}
	return diags
}

// validateDocumentsUpload checks the upload block against the rest of
// documents: each fixed column is declared in documents.columns with a type
// its value suits, or is folder or library (where every upload goes) with a
// value the API takes; and libraries isn't listed beside a fixed library, nor
// invite_library beside either. A
// max_bytes above the default deployment cap is only a warning, as the API's
// save makes it: a deployment can raise the cap, and requests are capped
// anyway.
func validateDocumentsUpload(d *DocumentsModel) diag.Diagnostics {
	var diags diag.Diagnostics
	u := d.Upload
	if u == nil {
		return diags
	}
	at := path.Root("documents").AtName("upload")

	if !u.MaxBytes.IsNull() && !u.MaxBytes.IsUnknown() && u.MaxBytes.ValueInt64() > documentUploadCap {
		diags.AddAttributeWarning(at.AtName("max_bytes"), "max_bytes above the default upload cap",
			fmt.Sprintf("%d is above the API's default deployment cap of %d bytes (25 MiB). Uploads are "+
				"capped by the deployment's DOCUMENT_UPLOAD_MAX_BYTES anyway, so this only applies where the "+
				"deployment raised it.",
				u.MaxBytes.ValueInt64(), documentUploadCap))
	}

	inviteLibrary := !u.InviteLibrary.IsNull() && !u.InviteLibrary.IsUnknown()
	if inviteLibrary && !u.Libraries.IsNull() && !u.Libraries.IsUnknown() {
		diags.AddAttributeError(at.AtName("invite_library"), "invite_library beside libraries",
			"invite_library = \"row\" lets an invite choose any library the row already has a folder in, so "+
				"libraries can't list them too: leave libraries out, or take invite_library out.")
	}
	if inviteLibrary && !u.Columns.IsUnknown() {
		if _, fixed := u.Columns.Elements()["library"]; fixed {
			diags.AddAttributeError(at.AtName("invite_library"), "invite_library beside a fixed library",
				"columns fixes library, so every upload goes to that library and no invite can choose one: "+
					"leave invite_library out, or take library out of columns.")
		}
	}

	if a := u.Allowed; a != nil {
		library := !a.Library.IsNull() && !a.Library.IsUnknown()
		folder := !a.Folder.IsNull() && !a.Folder.IsUnknown()
		if library && !u.Libraries.IsNull() && !u.Libraries.IsUnknown() {
			diags.AddAttributeError(at.AtName("allowed").AtName("library"), "allowed.library beside libraries",
				"libraries lists the libraries too: use allowed.library alone.")
		}
		if !u.Columns.IsNull() && !u.Columns.IsUnknown() {
			if _, fixed := u.Columns.Elements()["library"]; fixed && library {
				diags.AddAttributeError(at.AtName("allowed").AtName("library"), "allowed.library beside a fixed library",
					"columns fixes library, so every upload goes to that library: leave one of them out.")
			}
			if _, fixed := u.Columns.Elements()["folder"]; fixed && folder {
				diags.AddAttributeError(at.AtName("allowed").AtName("folder"), "allowed.folder beside a fixed folder",
					"columns fixes folder, so every upload goes to that folder: leave one of them out.")
			}
		}
	}

	// Until the columns are known, nothing can be checked against them.
	if u.Columns.IsNull() || u.Columns.IsUnknown() || d.Columns.IsUnknown() {
		return diags
	}
	if _, fixed := u.Columns.Elements()["library"]; fixed && !u.Libraries.IsNull() && !u.Libraries.IsUnknown() {
		diags.AddAttributeError(at.AtName("libraries"), "libraries beside a fixed library",
			"columns fixes library, so every upload goes to that library and no invite can choose one: "+
				"leave libraries out, or take library out of columns.")
	}
	declared := d.Columns.Elements() // empty when documents.columns is null
	names := make([]string, 0, len(u.Columns.Elements()))
	for name := range u.Columns.Elements() {
		names = append(names, name)
	}
	sort.Strings(names) // diagnostics in a stable order
	for _, name := range names {
		columnAt := at.AtName("columns").AtMapKey(name)
		// Where every upload goes: fields of every document, not declared columns.
		if name == "folder" || name == "library" {
			if value := knownString(u.Columns.Elements()[name]); value != nil {
				problem := documentFolderProblem(*value)
				if name == "library" {
					problem = documentLibraryProblem(*value)
				}
				if problem != "" {
					diags.AddAttributeError(columnAt, "Invalid upload "+name, problem)
				}
			}
			continue
		}
		t, ok := declared[name]
		if !ok {
			diags.AddAttributeError(columnAt, "Undeclared upload column",
				fmt.Sprintf("%q isn't declared in documents.columns: declare it there with its type "+
					"(e.g. %s = \"boolean\") before setting it on uploads.", name, name))
			continue
		}
		typ, value := knownString(t), knownString(u.Columns.Elements()[name])
		if typ == nil || value == nil {
			continue // unknown until apply
		}
		if problem := documentColumnValueProblem(*typ, *value); problem != "" {
			diags.AddAttributeError(columnAt, "Invalid upload column value",
				fmt.Sprintf("%q is a %s column: %s", name, *typ, problem))
		}
	}
	return diags
}

// knownString is a known string's value, or nil while null or unknown.
func knownString(v attr.Value) *string {
	s, ok := v.(types.String)
	if !ok || s.IsNull() || s.IsUnknown() {
		return nil
	}
	value := s.ValueString()
	return &value
}

// documentColumnValueProblem: whether value, written as a string, suits a
// column of type typ. string and datetime take any string.
func documentColumnValueProblem(typ, value string) string {
	switch typ {
	case "boolean":
		if value != "true" && value != "false" {
			return fmt.Sprintf("%q isn't a boolean; use \"true\" or \"false\".", value)
		}
	case "number":
		if _, ok := documentNumber(value); !ok {
			return fmt.Sprintf("%q isn't a number; write it like \"4\" or \"2.5\".", value)
		}
	}
	return ""
}

// documentNumber parses a number column's value as the JSON number it is sent
// as. A value JSON can't carry (too large for a float64) doesn't parse.
func documentNumber(value string) (float64, bool) {
	if !jsonNumberPattern.MatchString(value) {
		return 0, false
	}
	f, err := strconv.ParseFloat(value, 64)
	return f, err == nil
}

// parseDocumentFilter splits "field operator value" the way the API's
// parseFilterEntries does.
func parseDocumentFilter(entry string) (field, operator, problem string) {
	syntax := fmt.Sprintf("%q: expected field operator value (e.g. \"ShowOnPortal eq true\").", entry)
	field, rest, ok := strings.Cut(entry, " ")
	if !ok {
		return "", "", syntax
	}
	field = strings.TrimSpace(field)
	if strings.HasPrefix(field, "parent.") {
		return "", "", fmt.Sprintf("%q: a documents filter can only name document fields, not the row's.", entry)
	}
	rest = strings.TrimSpace(rest)
	// `in` takes a bracketed list, with or without a space before it:
	// "DocType in ('Invoice','Receipt')". The API parses the list itself.
	if m := inListPattern.FindStringSubmatch(rest); m != nil {
		if !strings.HasSuffix(strings.TrimSpace(m[1]), ")") {
			return "", "", fmt.Sprintf("%q: an 'in' list is bracketed, e.g. \"DocType in ('Invoice','Receipt')\".", entry)
		}
		return field, "in", ""
	}
	operator, value, ok := strings.Cut(rest, " ")
	if !ok {
		return "", "", syntax
	}
	operator = strings.ToLower(strings.TrimSpace(operator))
	if operator == "in" {
		return "", "", fmt.Sprintf("%q: an 'in' list is bracketed, e.g. \"DocType in ('Invoice','Receipt')\".", entry)
	}
	if !contains(allFilterOperators, operator) {
		return "", "", fmt.Sprintf("%q: unknown operator '%s'; use %s.", entry, operator, strings.Join(allFilterOperators, ", "))
	}
	if strings.TrimSpace(value) == "" {
		return "", "", syntax
	}
	return field, operator, ""
}

func contains(values []string, v string) bool {
	for _, candidate := range values {
		if candidate == v {
			return true
		}
	}
	return false
}

// ── Conversion ──────────────────────────────────────────────────────────

// documentsModelToJSON: an absent block sends no `documents` key at all, so a
// config without one publishes exactly what it did before the block existed.
// Optional attributes left out are left out of the JSON too.
func documentsModelToJSON(ctx context.Context, d *DocumentsModel, diags *diag.Diagnostics) *DocumentsJSON {
	if d == nil || d.Permission.IsNull() || d.Permission.IsUnknown() {
		return nil
	}
	out := &DocumentsJSON{
		Permission: d.Permission.ValueString(),
		Folder:     d.Folder.ValueString(),
		Filters:    tfListToStrings(ctx, d.Filters, diags),
	}
	var columns map[string]string
	if !d.Columns.IsNull() && !d.Columns.IsUnknown() {
		diags.Append(d.Columns.ElementsAs(ctx, &columns, false)...)
		if len(columns) > 0 {
			out.Columns = &DocumentColumnsJSON{Types: columns}
		}
	}
	out.Upload = documentsUploadModelToJSON(ctx, d.Upload, columns, diags)
	return out
}

// documentsUploadModelToJSON: no block, no key, so a documents block without
// upload publishes exactly what it did before upload existed. `upload {}` is
// sent as {}: uploads with the API's defaults. columnTypes is documents.columns.
func documentsUploadModelToJSON(ctx context.Context, u *DocumentsUploadModel, columnTypes map[string]string, diags *diag.Diagnostics) *DocumentsUploadJSON {
	if u == nil {
		return nil
	}
	out := &DocumentsUploadJSON{
		Extensions: tfListToStrings(ctx, u.Extensions, diags),
	}
	if !u.MaxBytes.IsNull() && !u.MaxBytes.IsUnknown() {
		maxBytes := u.MaxBytes.ValueInt64()
		out.MaxBytes = &maxBytes
	}
	// Sent as written, false included, so it reads back the same.
	if !u.Invites.IsNull() && !u.Invites.IsUnknown() {
		invites := u.Invites.ValueBool()
		out.Invites = &invites
	}
	// Left out when unset, so an upload block without it publishes what it did before.
	out.Libraries = tfListToStrings(ctx, u.Libraries, diags)
	if !u.InviteLibrary.IsNull() && !u.InviteLibrary.IsUnknown() {
		inviteLibrary := u.InviteLibrary.ValueString()
		out.InviteLibrary = &inviteLibrary
	}
	// Left out when unset; allowed = {} is sent as {}, as written.
	if u.Allowed != nil {
		out.Allowed = &DocumentsUploadAllowedJSON{
			Library: tfListToStrings(ctx, u.Allowed.Library, diags),
			Folder:  tfListToStrings(ctx, u.Allowed.Folder, diags),
		}
	}
	if !u.Columns.IsNull() && !u.Columns.IsUnknown() {
		var values map[string]string
		diags.Append(u.Columns.ElementsAs(ctx, &values, false)...)
		if len(values) > 0 {
			out.Columns = make(map[string]json.RawMessage, len(values))
			for name, value := range values {
				out.Columns[name] = documentColumnValueJSON(columnTypes[name], value)
			}
		}
	}
	return out
}

// documentColumnValueJSON sends a fixed column value as its declared type:
// "true" as true for a boolean, "4" as 4 for a number. Anything else, or a
// value that doesn't suit its type (ValidateConfig refuses those), goes as a
// string, which the API also accepts.
func documentColumnValueJSON(typ, value string) json.RawMessage {
	switch {
	case typ == "boolean" && (value == "true" || value == "false"):
		return json.RawMessage(value)
	case typ == "number":
		if _, ok := documentNumber(value); ok {
			return json.RawMessage(value)
		}
	}
	quoted, _ := json.Marshal(value) // a string always marshals
	return quoted
}

// documentsJSONToModel: absent and null both read back as no block. prior is
// the plan or state being refreshed; see documentColumnsToModel.
func documentsJSONToModel(d *DocumentsJSON, prior *DocumentsModel) *DocumentsModel {
	if d == nil {
		return nil
	}
	var priorUpload *DocumentsUploadModel
	if prior != nil {
		priorUpload = prior.Upload
	}
	return &DocumentsModel{
		Permission: types.StringValue(d.Permission),
		Folder:     stringOrNull(d.Folder),
		Columns:    documentColumnsToModel(d.Columns, prior),
		Filters:    stringsToTFListOrNull(d.Filters),
		Upload:     documentsUploadJSONToModel(d.Upload, priorUpload),
	}
}

// documentsUploadJSONToModel: absent and null read back as no block, {} as a
// block with every attribute null, matching `upload {}` in the config.
func documentsUploadJSONToModel(u *DocumentsUploadJSON, prior *DocumentsUploadModel) *DocumentsUploadModel {
	if u == nil {
		return nil
	}
	maxBytes := types.Int64Null()
	if u.MaxBytes != nil {
		maxBytes = types.Int64Value(*u.MaxBytes)
	}
	invites := types.BoolNull()
	if u.Invites != nil {
		invites = types.BoolValue(*u.Invites)
	}
	// libraries and inviteLibrary: absent and null (how a published hint
	// spells an unset key) both read back as unset.
	inviteLibrary := types.StringNull()
	if u.InviteLibrary != nil {
		inviteLibrary = types.StringValue(*u.InviteLibrary)
	}
	return &DocumentsUploadModel{
		MaxBytes:      maxBytes,
		Extensions:    stringsToTFListOrNull(u.Extensions),
		Columns:       documentUploadColumnsToModel(u.Columns, prior),
		Invites:       invites,
		Libraries:     stringsToTFListOrNull(u.Libraries),
		InviteLibrary: inviteLibrary,
		Allowed:       documentsUploadAllowedToModel(u.Allowed),
	}
}

// documentsUploadAllowedToModel: absent and null read back as unset, {} as an
// object with both lists null, matching allowed = {} in the config.
func documentsUploadAllowedToModel(a *DocumentsUploadAllowedJSON) *DocumentsUploadAllowedModel {
	if a == nil {
		return nil
	}
	return &DocumentsUploadAllowedModel{
		Library: stringsToTFListOrNull(a.Library),
		Folder:  stringsToTFListOrNull(a.Folder),
	}
}

// allowedLibraryValidator: a library's URL name where * may stand for any characters.
type allowedLibraryValidator struct{}

func (allowedLibraryValidator) Description(context.Context) string {
	return "must be a library's URL name, where * may stand for any characters"
}

func (v allowedLibraryValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (allowedLibraryValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if problem := documentLibraryProblem(strings.ReplaceAll(req.ConfigValue.ValueString(), "*", "x")); problem != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid allowed library", problem)
	}
}

// allowedFolderValidator: "" (the top) or a folder path below the row's folder
// where * may stand for any characters, written without outer slashes or
// spaces, as the API keeps it (so it reads back the same).
type allowedFolderValidator struct{}

func (allowedFolderValidator) Description(context.Context) string {
	return "must be \"\" or a folder path below the row's folder, where * may stand for any characters"
}

func (v allowedFolderValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (allowedFolderValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if value == "" {
		return
	}
	if strings.TrimSpace(value) != value || strings.Trim(value, "/") != value {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid allowed folder",
			fmt.Sprintf("%q: write it without spaces or slashes at either end (e.g. \"Photos/2026\").", value))
		return
	}
	if problem := documentFolderProblem(strings.ReplaceAll(value, "*", "x")); problem != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid allowed folder", problem)
	}
}

// documentUploadColumnsToModel reads the fixed values back as the strings the
// config writes: true as "true", 4 as "4", a string as itself. A number equal
// to the one already in the plan or state keeps that spelling ("4.0" stays
// "4.0"), since the API hands back the number, not the text it was sent. A
// null value is no value.
func documentUploadColumnsToModel(columns map[string]json.RawMessage, prior *DocumentsUploadModel) types.Map {
	var priorValues map[string]attr.Value
	if prior != nil && !prior.Columns.IsNull() && !prior.Columns.IsUnknown() {
		priorValues = prior.Columns.Elements()
	}
	values := make(map[string]string, len(columns))
	for name, raw := range columns {
		value, isNumber, ok := documentColumnValueString(raw)
		if !ok {
			continue
		}
		if p := knownString(priorValues[name]); isNumber && p != nil {
			if was, ok := documentNumber(*p); ok {
				if now, ok := documentNumber(value); ok && was == now {
					value = *p
				}
			}
		}
		values[name] = value
	}
	return stringMapOrNull(values)
}

// documentColumnValueString is one fixed value as a string, and whether the
// API sent it as a JSON number. ok is false for null.
func documentColumnValueString(raw json.RawMessage) (value string, isNumber, ok bool) {
	trimmed := bytes.TrimSpace(raw)
	switch {
	case len(trimmed) == 0 || string(trimmed) == "null":
		return "", false, false
	case trimmed[0] == '"':
		if err := json.Unmarshal(trimmed, &value); err == nil {
			return value, false, true
		}
	case trimmed[0] == '-' || (trimmed[0] >= '0' && trimmed[0] <= '9'):
		return string(trimmed), true, true
	}
	// true and false, and anything else (an object or array written outside
	// Terraform) as its JSON text, so the next apply puts the config back.
	return string(trimmed), false, true
}

// documentColumnsToModel reads columns back. The list form has no types: when
// it names exactly the columns already in the plan or state, those are kept
// (no diff); otherwise each name reads as "string", the type the API gives an
// untyped column, and the next apply writes the map form.
func documentColumnsToModel(c *DocumentColumnsJSON, prior *DocumentsModel) types.Map {
	if c == nil {
		return types.MapNull(types.StringType)
	}
	if c.Types != nil {
		return stringMapOrNull(c.Types)
	}
	if len(c.Names) == 0 {
		return types.MapNull(types.StringType)
	}
	if prior != nil && sameKeys(prior.Columns, c.Names) {
		return prior.Columns
	}
	untyped := make(map[string]string, len(c.Names))
	for _, name := range c.Names {
		untyped[name] = "string"
	}
	return stringMapOrNull(untyped)
}

func stringMapOrNull(m map[string]string) types.Map {
	if len(m) == 0 {
		return types.MapNull(types.StringType)
	}
	elements := make(map[string]attr.Value, len(m))
	for k, v := range m {
		elements[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elements)
}

func sameKeys(m types.Map, names []string) bool {
	if m.IsNull() || m.IsUnknown() {
		return false
	}
	elements := m.Elements()
	unique := map[string]bool{}
	for _, name := range names {
		if _, ok := elements[name]; !ok {
			return false
		}
		unique[name] = true
	}
	return len(unique) == len(elements)
}
