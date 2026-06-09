package main

import (
	"path/filepath"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/props"
)

// sampleAccounts / sampleTypes / sampleRows give the pickers and table a fixed,
// representative data set so frames are stable.
var sampleAccounts = []list.Item{
	accountRoleItem{accountID: "111111111111", accountName: "Production", roleName: "AdministratorAccess"},
	accountRoleItem{accountID: "222222222222", accountName: "Staging", roleName: "ReadOnly"},
	accountRoleItem{accountID: "333333333333", accountName: "Sandbox", roleName: "Developer"},
}

var sampleTypes = []list.Item{
	resourceTypeItem{typeName: "AWS::EC2::Instance"},
	resourceTypeItem{typeName: "AWS::EC2::SecurityGroup"},
	resourceTypeItem{typeName: "AWS::IAM::Role"},
	resourceTypeItem{typeName: "AWS::Lambda::Function"},
	resourceTypeItem{typeName: "AWS::S3::Bucket"},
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

// samplePageMsg builds a resourcesPageMsg for the given session scope. gen is
// taken from the model so the page passes the handler's generation guard.
func samplePageMsg(m model) resourcesPageMsg {
	scope := m.browseScope()
	return resourcesPageMsg{
		gen:         m.gen,
		ids:         sampleIDs,
		props:       sampleProps,
		typeName:    m.aws.typeName,
		targetScope: scope,
		scope:       scope,
		scopeKey:    scope.cacheKey(),
	}
}

// pageMsg builds a resourcesPageMsg from explicit id/prop pairs for the given
// session scope. Used by scenarios that need a tailored page (extra columns,
// long values) without mutating the shared sample set.
func pageMsg(m model, ids, props []string) resourcesPageMsg {
	scope := m.browseScope()
	return resourcesPageMsg{
		gen:         m.gen,
		ids:         ids,
		props:       props,
		typeName:    m.aws.typeName,
		targetScope: scope,
		scope:       scope,
		scopeKey:    scope.cacheKey(),
	}
}

// withSession installs a fixed awsSession so header/scope render
// deterministically without touching AWS. The header derives from m.aws, so the
// session scope is the only thing to set.
func withSession(m model) model {
	m.activeTarget = config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}
	m.browseRegionScopeID = "east"
	m.activeRegionScope = &resourceContextRuntime{
		context: config.RegionScope{
			ID:           "east",
			Alias:        "east",
			CredentialID: "sdk",
			Region:       "us-east-1",
		},
		creds: staticProvider("sdk-key"),
		identity: credentialIdentity{
			CredentialID: "sdk",
			Provider:     config.CredentialProviderSDKProfile,
			AccountID:    "111111111111",
			AccountName:  "Production",
			RoleName:     "AdministratorAccess",
		},
	}
	m.aws = &awsSession{
		accountID:   "111111111111",
		accountName: "Production",
		roleName:    "AdministratorAccess",
		region:      "us-east-1",
		typeName:    "AWS::EC2::Instance",
	}
	// Default column selection, as startResourceList would seed it.
	m.resourceList.cols = []string{"Arn"}
	m.propagateSize()
	return m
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
		_ = m.openContextTable(contextTableCredentials)
		return m
	}},
	{"context", "sso", func(t *testing.T) model {
		m := commandPaletteTargetModel(t)
		m.cfg.Credentials = append(m.cfg.Credentials, testSSORegistrationCredential("corp-sso", "corp"))
		m.creds = config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
			"corp-sso": validSSOCreds(),
		}}
		if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
			t.Fatalf("refresh context runtime: %v", issues)
		}
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contextTableCredentials)
		return m
	}},
	{"context", "resources", func(t *testing.T) model {
		m := commandPaletteTargetModel(t)
		m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
		_ = m.openContextTable(contextTableResources)
		return m
	}},

	// ---- device auth ----
	{"auth", "device", func(t *testing.T) model {
		m := newTestModel(t)
		reg := testSSORegistrationCredential("corp-sso", "corp")
		m.cfg.Credentials = append(m.cfg.Credentials, reg)
		m.deviceAuthSSORegistrationID = "corp-sso"
		m.deviceAuthSso = newSSORegistrationClient(*reg.SSORegistration, config.SSOCreds{})
		m.deviceAuthReturnState = screenResourceList
		m.state = screenDeviceAuth
		m.spinnerActive = true
		return step(m, deviceAuthStartedMsg{
			clientID:                "client-abc",
			clientSecret:            "secret-xyz",
			deviceCode:              "device-123",
			verificationURIComplete: "https://device.sso.us-east-1.amazonaws.com/?user_code=ABCD-EFGH",
			interval:                5,
			expiresIn:               600,
			registrationExpires:     time.Unix(0, 0),
		})
	}},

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
		m.resourceList.reset()
		return step(m, samplePageMsg(m))
	}},
	{"list", "empty", func(t *testing.T) model {
		// A type that returned no resources.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.resourceList.reset()
		return step(m, resourcesPageMsg{
			gen:      m.gen,
			ids:      nil,
			props:    nil,
			typeName: m.aws.typeName,
			scopeKey: m.browseScopeKey(),
		})
	}},
	{"list", "multi_column", func(t *testing.T) model {
		// Two property columns exercise the width split; a populated State cell
		// confirms the second column derives correctly. Built inline so the
		// shared sample set (and list/loaded) stays unchanged.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.resourceList.cols = []string{"Arn", "State"}
		// Re-sync table columns to the new selection (withSession propagated
		// with the default single column).
		m.propagateSize()
		m.resourceList.reset()
		ids := []string{"i-aaa", "i-bbb"}
		props := []string{
			`{"InstanceId":"i-aaa","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-aaa","State":"running"}`,
			`{"InstanceId":"i-bbb","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-bbb","State":"stopped"}`,
		}
		return step(m, pageMsg(m, ids, props))
	}},
	{"list", "long_value", func(t *testing.T) model {
		// A very long Arn exercises column truncation by the table at width 100.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.resourceList.reset()
		ids := []string{"i-longarn"}
		props := []string{`{"InstanceId":"i-longarn","Arn":"arn:aws:ec2:us-east-1:111111111111:instance/i-0123456789abcdef0123456789abcdef-this-is-a-deliberately-very-long-arn-to-force-truncation"}`}
		return step(m, pageMsg(m, ids, props))
	}},
	{"list", "no_columns", func(t *testing.T) model {
		// No property columns: Identifier takes the full width.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.resourceList.cols = nil
		// Re-sync table columns to the empty selection.
		m.propagateSize()
		m.resourceList.reset()
		return step(m, samplePageMsg(m))
	}},
	{"list", "more_below", func(t *testing.T) model {
		// A loaded page with more pages available but nothing in flight: the
		// pagination line under the table signals there are more rows below. The
		// token/loading are set directly to capture this steady state without
		// constructing a >prefetchAhead-row buffer.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.resourceList.reset()
		m = step(m, samplePageMsg(m))
		tok := "next-page-token"
		m.resourceList.nextToken = &tok
		m.resourceList.loading = false
		return m
	}},
	{"list", "loading_more", func(t *testing.T) model {
		// A next page is being fetched: the pagination line shows fetching-more
		// progress alongside the count loaded so far.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.resourceList.reset()
		m = step(m, samplePageMsg(m))
		tok := "next-page-token"
		m.resourceList.nextToken = &tok
		m.resourceList.loading = true
		return m
	}},
	{"list", "error", func(t *testing.T) model {
		// A failed page load surfaces in the status bar (via the discriminated
		// resourcesPageErrMsg, which also clears the list loading flag) without
		// leaving the current screen.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.resourceList.reset()
		return step(m, resourcesPageErrMsg{gen: m.gen, err: errStub("AWS::Foo::Bar does not support listing")})
	}},

	// ---- resource detail ----
	{"detail", "loaded", func(t *testing.T) model {
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.resourceDtl.reset("i-0abc123")
		m.resourceDtl.show("i-0abc123", props.PropertiesToYAML(`{"InstanceId":"i-0abc123","State":"running","InstanceType":"t3.micro","Tags":[{"Key":"Name","Value":"web-1"}]}`))
		return m
	}},
	{"detail", "loading", func(t *testing.T) model {
		// reset() with no detail content yet: the viewport shows "loading…".
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.resourceDtl.reset("i-0abc123")
		return m
	}},
	{"detail", "no_properties", func(t *testing.T) model {
		// An empty pretty body renders "(no properties returned)".
		m := withSession(newTestModel(t))
		m.state = screenResourceDetail
		m.resourceDtl.reset("i-0abc123")
		m.resourceDtl.show("i-0abc123", "")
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
		m.columnPicker.open(available, []string{"State", "Arn"})
		m.propagateSize()
		return m
	}},
	{"columns", "selected_focused", func(t *testing.T) model {
		// Same picker with the cursor on a selected, reorderable row.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayColumns
		available := []string{"Arn", "InstanceType", "PrivateIpAddress", "State", "SubnetId"}
		m.columnPicker.open(available, []string{"State", "Arn"})
		m.columnPicker.tbl.SetCursor(2)
		m.columnPicker.rebuildRows()
		m.propagateSize()
		return m
	}},
	{"columns", "empty_selected", func(t *testing.T) model {
		// No current property columns: only the implicit Identifier row is marked.
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayColumns
		available := []string{"Arn", "InstanceType", "PrivateIpAddress", "State", "SubnetId"}
		m.columnPicker.open(available, nil)
		m.propagateSize()
		return m
	}},
	{"columns", "schema_unavailable", func(t *testing.T) model {
		// When the schema can't load, the picker falls back to observed columns
		// and shows this status (mirrors screen_columns.go's exact wording).
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayColumns
		m.columnPicker.open([]string{"Arn", "State"}, []string{"Arn"})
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
		m.resourceList.reset()
		m = step(m, samplePageMsg(m))
		m.resourceList.tbl.SetCursor(m.resourceList.idIndex["bucket-beta"])
		m.openDeleteOverlay()
		return m
	}},

	{"overlay", "confirm_create", func(t *testing.T) model {
		// The create submit confirmation (shown after a valid $EDITOR close).
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.overlay = overlayConfirm
		m.confirm.openCreate(m.aws.typeName, "BucketName: my-bucket\n")
		m.propagateSize()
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

type errStub string

func (e errStub) Error() string { return string(e) }
