package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"path/filepath"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/props"
)

// sampleAccounts / sampleTypes / sampleRows give the pickers and table a fixed,
// representative data set so frames are stable.
var sampleAccounts = []list.Item{
	contexts.AccountRoleItem{AccountID: "111111111111", AccountName: "Production", RoleName: "AdministratorAccess"},
	contexts.AccountRoleItem{AccountID: "222222222222", AccountName: "Staging", RoleName: "ReadOnly"},
	contexts.AccountRoleItem{AccountID: "333333333333", AccountName: "Sandbox", RoleName: "Developer"},
}

var sampleTypes = []list.Item{
	resourceTypeItem{typeName: "AWS::EC2::Instance"},
	resourceTypeItem{typeName: "AWS::EC2::SecurityGroup"},
	resourceTypeItem{typeName: "AWS::IAM::Role"},
	resourceTypeItem{typeName: "AWS::Lambda::Function"},
	resourceTypeItem{typeName: "AWS::S3::Bucket"},
}

// sampleTypeRows is a fixed catalogue for the `types` table goldens: mutability/
// status variety plus one type enabled nowhere in scope (SQS, faint) and one
// uncached type (IAM::Role, blank cells / LR??? ops). ScopeActive is true so the
// faint rule is exercised.
func sampleTypeRows() []contexts.TypeRow {
	return []contexts.TypeRow{
		{Name: "AWS::EC2::Instance", Description: "An EC2 instance", Status: "LIVE", ProvisioningType: "FULLY_MUTABLE", EnabledInScope: true, ScopeActive: true},
		{Name: "AWS::IAM::Role", ProvisioningType: "", EnabledInScope: true, ScopeActive: true},
		{Name: "AWS::Logs::LogGroup", Description: "A CloudWatch log group", Status: "LIVE", ProvisioningType: "IMMUTABLE", EnabledInScope: true, ScopeActive: true},
		{Name: "AWS::S3::Bucket", Description: "An S3 bucket", Status: "DEPRECATED", ProvisioningType: "NON_PROVISIONABLE", EnabledInScope: true, ScopeActive: true},
		{Name: "AWS::SQS::Queue", Description: "An SQS queue", Status: "LIVE", ProvisioningType: "FULLY_MUTABLE", EnabledInScope: false, ScopeActive: true},
	}
}

// sampleSDKProfileRows is a fixed discovered-profile set for the SDK profile
// picker goldens: kind/region variety, one enrichment-blank row (a profile
// that failed to load), and one row whose profile already backs a credential
// (exists, not re-creatable).
func sampleSDKProfileRows() []contexts.SDKProfileRow {
	return []contexts.SDKProfileRow{
		{Item: contexts.SDKProfileItem{Name: "default", Kind: "static", Region: "us-east-1"}, Alias: "default"},
		{Item: contexts.SDKProfileItem{Name: "prod-admin", Kind: "sso", Region: "us-west-2"}, Alias: "prod-admin"},
		{Item: contexts.SDKProfileItem{Name: "prod-readonly", Kind: "assume-role", Region: "us-west-2"}, Alias: "prod-readonly"},
		{Item: contexts.SDKProfileItem{Name: "broken"}, Alias: "broken"},
		{Item: contexts.SDKProfileItem{Name: "staging", Kind: "static", Region: "eu-west-1"}, Alias: "staging", Exists: true},
	}
}

// sampleResource pairs an identifier with a CloudControl Properties JSON blob,
// so list rows are built through the real parseProps logic (including a nested
// Arn) rather than hand-faked cells.
type sampleResource struct {
	id    string
	props string
}

var sampleResources = []sampleResource{
	{id: "bucket-alpha", props: `{"BucketName":"bucket-alpha","Arn":"arn:aws:s3:::bucket-alpha"}`},
	// lowercase key + nested under a sub-object exercises the case-insensitive
	// recursive Arn lookup.
	{id: "bucket-beta", props: `{"BucketName":"bucket-beta","Metadata":{"arn":"arn:aws:s3:::bucket-beta"}}`},
	// no Arn at all -> empty cell.
	{id: "bucket-gamma", props: `{"BucketName":"bucket-gamma"}`},
}

// sampleEncodedPolicyRoleProps is an IAM-Role-shaped Properties document whose
// AssumeRolePolicyDocument is the RFC 3986 URL-encoding of the minified policy
// {"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":
// {"Service":"ec2.amazonaws.com"},"Action":"sts:AssumeRole"}]} — the form the
// IAM API returns. The detail render must expand it; export must not.
const sampleEncodedPolicyRoleProps = `{"RoleName":"app-role","Path":"/","AssumeRolePolicyDocument":"%7B%22Version%22%3A%222012-10-17%22%2C%22Statement%22%3A%5B%7B%22Effect%22%3A%22Allow%22%2C%22Principal%22%3A%7B%22Service%22%3A%22ec2.amazonaws.com%22%7D%2C%22Action%22%3A%22sts%3AAssumeRole%22%7D%5D%7D"}`

// sampleIDs / sampleProps mirror a ListResources page: the screen derives cells
// from these + the selected columns, exactly as loadResourcesCmd feeds it. (Note
// that ListResources only returns the primary identifier in real life; these
// fuller blobs let the rendering tests exercise cell derivation without a detail
// fan-out, since cellValues reads listProps when no detail is cached.)
var sampleIDs, sampleProps = buildSamplePage()

func buildSamplePage() ([]string, []string) {
	ids := make([]string, 0, len(sampleResources))
	props := make([]string, 0, len(sampleResources))
	for _, r := range sampleResources {
		ids = append(ids, r.id)
		props = append(props, r.props)
	}
	return ids, props
}

// samplePageMsg builds a browse.PageMsg for the given session scope. gen is
// taken from the model so the page passes the handler's generation guard.
func samplePageMsg(m model) browse.PageMsg {
	return browse.PageMsg{
		Stamp:    m.currentStamp(),
		IDs:      sampleIDs,
		Props:    sampleProps,
		RowScope: m.browseScope(),
	}
}

// pageMsg builds a browse.PageMsg from explicit id/prop pairs for the given
// session scope. Used by scenarios that need a tailored page (extra columns,
// long values) without mutating the shared sample set.
func pageMsg(m model, ids, props []string) browse.PageMsg {
	return browse.PageMsg{
		Stamp:    m.currentStamp(),
		IDs:      ids,
		Props:    props,
		RowScope: m.browseScope(),
	}
}

// loadTypes installs the resource-type items into the picker and applies the
// given prompt query. This builds the exact prompt state to render without
// running the message pump.
func loadTypes(m model, query string) model {
	m.resourceType.setItems(sampleTypes)
	m.resourceType.prompt.SetValue(query)
	m.resourceType.refreshPromptCompletions(&m)
	return m
}

// viewCase is one rendering scenario: build the model in a specific state, then
// the loop renders it and asserts testdata/<screen>/<name>.golden. build takes
// *testing.T because newTestModel needs t.TempDir().
type viewCase struct {
	screen string // testdata subfolder
	name   string // golden basename within that subfolder
	build  func(t *testing.T) model
}

// viewCases enumerates every snapshotted rendering state. Each renders View() as
// a pure function of the constructed state — no message pump (command behaviour
// is out of scope for rendering tests; see the package note in expect_test.go).
// Adding coverage is one struct literal here.
var viewCases = []viewCase{
	// ---- context tables ----
	{"context", "credentials", func(t *testing.T) model {
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableCredentials)
		return m
	}},
	{"context", "sso", func(t *testing.T) model {
		m := commandPaletteTargetModel(t)
		m.cfg.Credentials = append(m.cfg.Credentials, testSSORegistrationCredential("corp-sso", "corp"))
		m.contexts.Creds = config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
			"corp-sso": validSSOCreds(),
		}}
		if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
			t.Fatalf("refresh context runtime: %v", issues)
		}
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableCredentials)
		return m
	}},
	{"context", "resources", func(t *testing.T) model {
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableResources)
		return m
	}},
	{"context", "sso_role_picker_filtered", func(t *testing.T) model {
		// The SSO account-role picker with a COMMITTED '/' filter: asserts the
		// picker-filter chrome — the narrowed candidate rows and the [/admin]
		// title badge — that the package-level filter tests don't render.
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableCredentials)
		m.contexts.Table.SSORoleFlow.Rows = []contexts.AccountRoleRow{
			{RegistrationID: "reg1", RegistrationAlias: "myorg", Item: contexts.AccountRoleItem{AccountID: "111111111111", AccountName: "Prod", RoleName: "Admin"}, Alias: "prod-admin"},
			{RegistrationID: "reg1", RegistrationAlias: "myorg", Item: contexts.AccountRoleItem{AccountID: "222222222222", AccountName: "Dev", RoleName: "ReadOnly"}, Alias: "dev-readonly"},
			{RegistrationID: "reg1", RegistrationAlias: "myorg", Item: contexts.AccountRoleItem{AccountID: "333333333333", AccountName: "Staging", RoleName: "Admin"}, Alias: "staging-admin"},
		}
		m.contexts.Table.Mode = contexts.TableModeA1SSSOAccountRoles
		m.contexts.Table.SSORoleFlow.RebuildRows(&m.contexts.Table)
		// Re-propagate the window size: the synthetic mode flip above skips the
		// real transition's sizing pass for the picker's inner table.
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		m = step(m, hotkey('/'))
		for _, ch := range "admin" {
			m = step(m, hotkey(ch))
		}
		m = step(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // commit: rows narrowed, [/admin] badge
		return m
	}},
	{"context", "sdk_profile_picker", func(t *testing.T) model {
		// The SDK profile picker populated from discovery: alias defaults,
		// profile/type/region columns, and an existing-credential row in the
		// "exists" state.
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableCredentials)
		m.contexts.Table.SDKProfileFlow.Rows = sampleSDKProfileRows()
		m.contexts.Table.Mode = contexts.TableModeSDKProfilePicker
		m.contexts.Table.SDKProfileFlow.RebuildRows(&m.contexts.Table)
		// Re-propagate the window size: the synthetic mode flip above skips the
		// real transition's sizing pass for the picker's inner table.
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		return m
	}},
	{"context", "sdk_profile_picker_empty", func(t *testing.T) model {
		// Discovery found nothing (no load in flight): the empty state points
		// at the manual-entry fallback.
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableCredentials)
		m.contexts.Table.Mode = contexts.TableModeSDKProfilePicker
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		return m
	}},
	{"context", "sdk_profile_picker_filtered", func(t *testing.T) model {
		// A COMMITTED '/prod' filter: narrowed candidate rows plus the
		// [/prod] title badge.
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableCredentials)
		m.contexts.Table.SDKProfileFlow.Rows = sampleSDKProfileRows()
		m.contexts.Table.Mode = contexts.TableModeSDKProfilePicker
		m.contexts.Table.SDKProfileFlow.RebuildRows(&m.contexts.Table)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		m = step(m, hotkey('/'))
		for _, ch := range "prod" {
			m = step(m, hotkey(ch))
		}
		m = step(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // commit: rows narrowed, [/prod] badge
		return m
	}},
	{"context", "types", func(t *testing.T) model {
		// The types table with a scope active: the catalogue renders Type /
		// Description / Status / Mutability / Ops, and the type enabled nowhere
		// in scope (AWS::SQS::Queue, EnabledInScope=false) renders Faint — though
		// ansi.Strip flattens the dim escape in the golden, so the faint
		// derivation is asserted in the contexts package tests.
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableTypes)
		m.contexts.Table.TypeRows = sampleTypeRows()
		m.contexts.RebuildTypeRows()
		// Re-propagate the window size: openContextTable populated rows before the
		// synthetic TypeRows injection, so re-size the inner table to fill height.
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		return m
	}},
	{"context", "types_filtered", func(t *testing.T) model {
		// A committed '/sqs' filter narrows the catalogue to the SQS type.
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contexts.TableTypes)
		m.contexts.Table.TypeRows = sampleTypeRows()
		m.contexts.RebuildTypeRows()
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		m = step(m, hotkey('/'))
		for _, ch := range "sqs" {
			m = step(m, hotkey(ch))
		}
		m = step(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // commit
		return m
	}},

	// ---- device auth ----

	// ---- resource-type picker ----
	{"type", "picker", func(t *testing.T) model {
		m := withSession(newTestModel(t))
		m.aws.typeName = ""
		m.state = screenResourceType
		return loadTypes(m, "")
	}},
	{"type", "filtered", func(t *testing.T) model {
		// "ec2" fuzzy-narrows to the two EC2 types.
		m := withSession(newTestModel(t))
		m.aws.typeName = ""
		m.state = screenResourceType
		return loadTypes(m, "ec2")
	}},
	{"type", "no_match", func(t *testing.T) model {
		// A query that matches nothing exercises the empty-filter rendering.
		m := withSession(newTestModel(t))
		m.aws.typeName = ""
		m.state = screenResourceType
		return loadTypes(m, "zzz")
	}},
	{"overlay", "type_palette", func(t *testing.T) model {
		// The ':' type-palette overlay layered over the browser.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayTypePalette
		return loadTypes(m, "")
	}},

	// ---- resource list ----
	{"list", "loaded", func(t *testing.T) model {
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		return step(m, samplePageMsg(m))
	}},
	{"list", "readonly", func(t *testing.T) model {
		// Read-only mode: the header scope shows the subtle [RO] indicator.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		m.readOnly = true
		return step(m, samplePageMsg(m))
	}},
	{"list", "empty", func(t *testing.T) model {
		// A type that returned no resources.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		return step(m, browse.PageMsg{
			Stamp: m.currentStamp(),
			IDs:   nil,
			Props: nil,
		})
	}},
	{"list", "multi_column", func(t *testing.T) model {
		// Two property columns exercise the width split; a populated State cell
		// confirms the second column derives correctly. Built inline so the
		// shared sample set (and list/loaded) stays unchanged.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Cols = []string{"Arn", "State"}
		// Re-sync table columns to the new selection (withSession propagated
		// with the default single column).
		m.propagateSize()
		m.browse.List.Reset()
		ids := []string{"i-aaa", "i-bbb"}
		props := []string{
			`{"InstanceId":"i-aaa","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-aaa","State":"running"}`,
			`{"InstanceId":"i-bbb","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-bbb","State":"stopped"}`,
		}
		return step(m, pageMsg(m, ids, props))
	}},
	{"list", "sorted_asc", func(t *testing.T) model {
		// Digit 3 addresses the second data column (State): ascending sort
		// reorders the displayed rows (pending < running < stopped) and the
		// header shows the ↑ indicator on State.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Cols = []string{"Arn", "State"}
		m.propagateSize()
		m.browse.List.Reset()
		ids := []string{"i-aaa", "i-bbb", "i-ccc"}
		props := []string{
			`{"InstanceId":"i-aaa","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-aaa","State":"stopped"}`,
			`{"InstanceId":"i-bbb","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-bbb","State":"running"}`,
			`{"InstanceId":"i-ccc","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-ccc","State":"pending"}`,
		}
		m = step(m, pageMsg(m, ids, props))
		return step(m, hotkey('3'))
	}},
	{"list", "sorted_desc", func(t *testing.T) model {
		// A second press flips to descending: order reverses and the header
		// indicator flips to ↓.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Cols = []string{"Arn", "State"}
		m.propagateSize()
		m.browse.List.Reset()
		ids := []string{"i-aaa", "i-bbb", "i-ccc"}
		props := []string{
			`{"InstanceId":"i-aaa","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-aaa","State":"stopped"}`,
			`{"InstanceId":"i-bbb","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-bbb","State":"running"}`,
			`{"InstanceId":"i-ccc","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-ccc","State":"pending"}`,
		}
		m = step(m, pageMsg(m, ids, props))
		return drive(m, hotkey('3'), hotkey('3'))
	}},
	{"list", "tag_column", func(t *testing.T) model {
		// A tag:Team column renders tag values from both CloudFormation Tags
		// shapes; the row without the tag keeps a sparse empty cell.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Cols = []string{"tag:Team", "State"}
		m.propagateSize()
		m.browse.List.Reset()
		ids := []string{"i-list", "i-map", "i-bare"}
		props := []string{
			`{"InstanceId":"i-list","State":"running","Tags":[{"Key":"Team","Value":"core"}]}`,
			`{"InstanceId":"i-map","State":"stopped","Tags":{"Team":"infra"}}`,
			`{"InstanceId":"i-bare","State":"pending"}`,
		}
		return step(m, pageMsg(m, ids, props))
	}},
	{"list", "long_value", func(t *testing.T) model {
		// A very long Arn exercises column truncation by the table at width 100.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		ids := []string{"i-longarn"}
		props := []string{`{"InstanceId":"i-longarn","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-0123456789abcdef0123456789abcdef-this-is-a-deliberately-very-long-arn-to-force-truncation"}`}
		return step(m, pageMsg(m, ids, props))
	}},
	{"list", "no_columns", func(t *testing.T) model {
		// No property columns: Identifier takes the full width.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Cols = nil
		// Re-sync table columns to the empty selection.
		m.propagateSize()
		m.browse.List.Reset()
		return step(m, samplePageMsg(m))
	}},
	{"list", "more_below", func(t *testing.T) model {
		// A loaded page with more pages available but nothing in flight: the
		// pagination line under the table signals there are more rows below. The
		// token/loading are set directly to capture this steady state without
		// constructing a >prefetchAhead-row buffer.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		m = step(m, samplePageMsg(m))
		tok := "next-page-token"
		m.browse.List.NextToken = &tok
		m.browse.List.Loading = false
		return m
	}},
	{"list", "loading_more", func(t *testing.T) model {
		// A next page is being fetched: the pagination line shows fetching-more
		// progress alongside the count loaded so far.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		m = step(m, samplePageMsg(m))
		tok := "next-page-token"
		m.browse.List.NextToken = &tok
		m.browse.List.Loading = true
		return m
	}},
	{"list", "error", func(t *testing.T) model {
		// A failed page load opens the error modal (via the discriminated
		// browse.PageErrMsg, which also clears the list loading flag) over the
		// current screen.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		return step(m, browse.PageErrMsg{Stamp: browseStamp{Gen: m.gen}, Err: errStub("AWS::Foo::Bar does not support listing")})
	}},

	// ---- resource detail ----
	{"detail", "loaded", func(t *testing.T) model {
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.browse.Detail.Reset("i-0abc123")
		m.browse.Detail.Show("i-0abc123", props.PropertiesToYAML(`{"InstanceId":"i-0abc123","State":"running","InstanceType":"t3.micro","Tags":[{"Key":"Name","Value":"web-1"}]}`))
		return m
	}},
	{"detail", "loading", func(t *testing.T) model {
		// reset() with no detail content yet: the viewport shows "loading…".
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.browse.Detail.Reset("i-0abc123")
		return m
	}},
	{"detail", "policy_document", func(t *testing.T) model {
		// An IAM role whose AssumeRolePolicyDocument arrives URL-encoded
		// minified JSON: the display render expands it into an indented YAML
		// block (render-time only — the raw cached JSON stays encoded).
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.browse.Detail.Reset("app-role")
		m.browse.Detail.ShowJSON("app-role", sampleEncodedPolicyRoleProps)
		return m
	}},
	{"detail", "no_properties", func(t *testing.T) model {
		// An empty pretty body renders "(no properties returned)".
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.browse.Detail.Reset("i-0abc123")
		m.browse.Detail.Show("i-0abc123", "")
		return m
	}},
	{"detail", "search", func(t *testing.T) model {
		// Inline `/` search committed over the detail text: search bar with the
		// match counter, viewport highlighting the matches.
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.browse.Detail.Reset("i-0abc123")
		m.browse.Detail.Show("i-0abc123", props.PropertiesToYAML(`{"InstanceId":"i-0abc123","State":"running","InstanceType":"t3.micro","Tags":[{"Key":"Name","Value":"running-web"}]}`))
		m = drive(m, hotkey('/'))
		for _, r := range "running" {
			m = drive(m, hotkey(r))
		}
		return drive(m, keyName(tea.KeyEnter))
	}},
	{"detail", "search_no_match", func(t *testing.T) model {
		// A query with no occurrences: the bar reports "no matches" and the
		// viewport keeps every line visible (the search never hides content).
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.browse.Detail.Reset("i-0abc123")
		m.browse.Detail.Show("i-0abc123", props.PropertiesToYAML(`{"InstanceId":"i-0abc123","State":"running"}`))
		m = drive(m, hotkey('/'))
		for _, r := range "zzz" {
			m = drive(m, hotkey(r))
		}
		return m
	}},

	// ---- column picker overlay ----
	{"columns", "available_focused", func(t *testing.T) model {
		// The single column table lists selected and available columns in one
		// ordered working copy.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayColumns
		available := []string{"Arn", "InstanceType", "PrivateIpAddress", "State", "SubnetId"}
		m.browse.Columns.Open(available, []string{"State", "Arn"})
		m.propagateSize()
		return m
	}},
	{"columns", "selected_focused", func(t *testing.T) model {
		// Same picker with the cursor on a selected, reorderable row.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayColumns
		available := []string{"Arn", "InstanceType", "PrivateIpAddress", "State", "SubnetId"}
		m.browse.Columns.Open(available, []string{"State", "Arn"})
		m.browse.Columns.Tbl.SetCursor(2)
		m.browse.Columns.RebuildRows()
		m.propagateSize()
		return m
	}},
	{"columns", "empty_selected", func(t *testing.T) model {
		// No current property columns: only the implicit Identifier row is marked.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayColumns
		available := []string{"Arn", "InstanceType", "PrivateIpAddress", "State", "SubnetId"}
		m.browse.Columns.Open(available, nil)
		m.propagateSize()
		return m
	}},
	{"columns", "tag_form", func(t *testing.T) model {
		// The t tag-key form over the picker: typed key text and the
		// add/cancel help line.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayColumns
		m.browse.Columns.Open([]string{"Arn", "State"}, []string{"Arn"})
		m.propagateSize()
		m = step(m, hotkey('t'))
		return typeChars(m, "Team")
	}},
	{"columns", "schema_unavailable", func(t *testing.T) model {
		// When the schema can't load, the picker falls back to observed columns
		// and shows this status (mirrors screen_columns.go's exact wording).
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayColumns
		m.browse.Columns.Open([]string{"Arn", "State"}, []string{"Arn"})
		m.status = "schema unavailable; columns from observed data"
		m.propagateSize()
		return m
	}},

	// ---- confirm overlay (delete / create submit) ----
	{"overlay", "confirm_delete", func(t *testing.T) model {
		// The delete confirmation layered over the browser, seeded with the
		// selected row's identifier; header shows the [confirm] label.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.browse.List.Reset()
		m = step(m, samplePageMsg(m))
		m.browse.List.Tbl.SetCursor(m.browse.List.IDIndex["bucket-beta"])
		m.openDeleteOverlay()
		return m
	}},

	{"overlay", "confirm_create", func(t *testing.T) model {
		// The create submit confirmation (shown after a valid $EDITOR close).
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayConfirm
		m.mutate.Confirm.OpenCreate(m.aws.typeName, "BucketName: my-bucket\n")
		m.propagateSize()
		return m
	}},

	// ---- bulk tag editor (form + confirm) ----
	{"overlay", "tag_editor", func(t *testing.T) model {
		// The T tag editor form over two marked rows: operation selector on
		// set, key and value typed, [tags] header label.
		m := browsingWithRows(t)
		m = drive(m, spaceKey())
		m.browse.List.Tbl.SetCursor(2)
		m = drive(m, spaceKey())
		m = drive(m, hotkey('T'))
		m = typeChars(m, "Team")
		m = drive(m, keyName(tea.KeyTab))
		return typeChars(m, "blue")
	}},
	{"overlay", "confirm_tags", func(t *testing.T) model {
		// Stage two: the marked-rows table with origin scopes and the
		// "modifies N resources" danger line.
		m := browsingWithRows(t)
		m = drive(m, spaceKey())
		m.browse.List.Tbl.SetCursor(2)
		m = drive(m, spaceKey())
		m = drive(m, hotkey('T'))
		m = typeChars(m, "Team")
		m = drive(m, keyName(tea.KeyTab))
		m = typeChars(m, "blue")
		return drive(m, keyName(tea.KeyEnter))
	}},

	// ---- related references + peek ----
	{"related", "populated", func(t *testing.T) model {
		// The related-references table over the browser: a scalar ref, a
		// fanned-out array, and a dimmed secondary-key row.
		m := browsingWithRows(t)
		m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
		return drive(m, hotkey('o'))
	}},
	{"related", "empty", func(t *testing.T) model {
		m := browsingWithRows(t)
		m = cacheActiveDetail(m, "bucket-alpha", `{"InstanceId":"i-1"}`)
		return drive(m, hotkey('o'))
	}},
	{"related", "over_detail", func(t *testing.T) model {
		// The modal centered over the OPEN DETAIL view; the <related> crumb
		// replaces the detail's <yaml> crumb.
		m := browsingWithRows(t)
		m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
		return drive(m, keyName(tea.KeyEnter), hotkey('o'))
	}},
	{"peek", "loaded", func(t *testing.T) model {
		// Enter on the jumpable SubnetId row peeks the subnet's YAML in the
		// row's origin scope; the browse list stays the active target.
		m := browsingWithRows(t)
		m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
		m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345", subnetDetailJSON)
		m = drive(m, hotkey('o'))
		m.related.tbl.SetCursor(4) // SubnetId row
		return drive(m, keyName(tea.KeyEnter))
	}},
	{"related", "scanning", func(t *testing.T) model {
		// A secondary-key list-scan in flight: the toast shows the
		// "searching <type>… (page N)" progress while the related modal stays
		// open. State set synthetically (view cases run no command pump); the
		// live spinner is deliberately left off so the frame is deterministic.
		m := browsingWithRows(t)
		m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
		m = drive(m, hotkey('o'))
		m.related.scan = relatedScan{
			gen: 1, active: true, target: "AWS::EC2::SecurityGroup",
			value: "sg-secondary-99", field: "GroupId", page: 2,
			scope: m.browseScope(), srcField: "SecurityGroupRef",
		}
		m.status = scanStatus("AWS::EC2::SecurityGroup", 2)
		return m
	}},
}

// TestViews renders every viewCase and asserts its golden under
// testdata/<screen>/<name>.golden. assertGolden creates the subfolder under
// -update. Filter a group with e.g. `go test -run TestViews/list`.
func TestViews(t *testing.T) {
	for _, c := range viewCases {
		t.Run(c.screen+"/"+c.name, func(t *testing.T) {
			m := c.build(t)
			assertGolden(t, filepath.Join(c.screen, c.name), frame(m))
		})
	}
}
