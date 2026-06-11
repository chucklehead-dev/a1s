package main

// Peek tests: enter on a jumpable related row opens a read-only YAML peek of
// the target resource in the row's origin scope WITHOUT mutating the browse
// target; esc unwinds one level; peeks chain via 'o'; the fetch is guarded by
// peek token. Pure-state (Cmds discarded) per docs/TESTING.md.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

const subnetDetailJSON = `{"SubnetId":"subnet-12345","VpcId":"vpc-9"}`

// relatedOpenOnInstance opens the related overlay for bucket-alpha with the
// instance detail cached, parking the cursor on the jumpable SubnetId row.
func relatedOpenOnInstance(t *testing.T) model {
	t.Helper()
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
	m = drive(m, hotkey('o'))
	if m.overlay != overlayRelated {
		t.Fatalf("overlay = %v, want overlayRelated", m.overlay)
	}
	// rows (catalog path order): HostResourceGroupArn, IamInstanceProfile,
	// SecurityGroupIds[0], SecurityGroupIds[1], SubnetId
	m.related.tbl.SetCursor(4)
	return m
}

func TestPeekOpensFromJumpableRelatedRow(t *testing.T) {
	m := relatedOpenOnInstance(t)
	// Pre-cache the target's detail so the peek opens loaded (no command).
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345", subnetDetailJSON)

	m = drive(m, keyName(tea.KeyEnter))

	if m.overlay != overlayPeek {
		t.Fatalf("overlay = %v, want overlayPeek", m.overlay)
	}
	if len(m.peeks) != 1 {
		t.Fatalf("peeks = %d, want 1", len(m.peeks))
	}
	top := m.peekTop()
	if top.typeName != "AWS::EC2::Subnet" || top.ref.Identifier != "subnet-12345" {
		t.Fatalf("peek target = %s %q", top.typeName, top.ref.Identifier)
	}
	if top.ref.Scope.CacheKey() != m.browseScope().CacheKey() {
		t.Fatalf("peek scope = %q, want the row's origin scope %q", top.ref.Scope.CacheKey(), m.browseScope().CacheKey())
	}
	if !top.detail.Loaded() {
		t.Fatal("cached target detail should render immediately")
	}
	got := frame(m)
	if !strings.Contains(got, "peek 1 · AWS::EC2::Subnet") {
		t.Fatalf("frame missing peek breadcrumb:\n%s", got)
	}
	if !strings.Contains(got, "VpcId: vpc-9") {
		t.Fatalf("frame missing peeked YAML:\n%s", got)
	}
}

func TestPeekDoesNotMutateBrowseTarget(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345", subnetDetailJSON)
	genBefore, typeBefore, rowsBefore := m.gen, m.aws.typeName, len(m.browse.List.IDs)

	m = drive(m, keyName(tea.KeyEnter))

	if m.gen != genBefore || m.aws.typeName != typeBefore || len(m.browse.List.IDs) != rowsBefore {
		t.Fatalf("browse target mutated: gen %d->%d type %q->%q rows %d->%d",
			genBefore, m.gen, typeBefore, m.aws.typeName, rowsBefore, len(m.browse.List.IDs))
	}
	if m.state != screenResourceList {
		t.Fatalf("state = %v, want list under the peek", m.state)
	}
}

func TestPeekSecondaryKeyRowIsNotJumpable(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m.related.tbl.SetCursor(1) // IamInstanceProfile: secondary key

	m = drive(m, keyName(tea.KeyEnter))

	if m.overlay != overlayRelated {
		t.Fatalf("overlay = %v, want related (no jump)", m.overlay)
	}
	if len(m.peeks) != 0 {
		t.Fatalf("peeks = %d, want 0", len(m.peeks))
	}
	if !strings.Contains(m.status, "secondary key") {
		t.Fatalf("status = %q, want a secondary-key notice", m.status)
	}
}

func TestPeekResultRendersAndIsTokenGuarded(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m = drive(m, keyName(tea.KeyEnter)) // no cached target: peek opens loading
	if m.overlay != overlayPeek || m.peekTop().detail.Loaded() {
		t.Fatalf("want a loading peek, got overlay %v", m.overlay)
	}
	token := m.peekTop().token

	// A result for a foreign token (e.g. an abandoned earlier peek) is dropped.
	m = step(m, peekDetailReadyMsg{Token: token - 1, TypeName: "AWS::EC2::Subnet",
		Ref: m.peekTop().ref, JSON: subnetDetailJSON})
	if m.peekTop().detail.Loaded() {
		t.Fatal("foreign-token result must not render")
	}

	m = step(m, peekDetailReadyMsg{Token: token, TypeName: "AWS::EC2::Subnet",
		Ref: m.peekTop().ref, JSON: subnetDetailJSON})
	if !m.peekTop().detail.Loaded() {
		t.Fatal("matching-token result should render")
	}
	if got := frame(m); !strings.Contains(got, "VpcId: vpc-9") {
		t.Fatalf("frame missing peeked YAML:\n%s", got)
	}
	// The result is cached under the peeked type, so re-peeking is instant.
	if _, ok := m.fetch.Cached(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345"); !ok {
		t.Fatal("peek result should be stored in the detail cache")
	}
}

func TestPeekPoppedDropsLateResult(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m = drive(m, keyName(tea.KeyEnter))
	token := m.peekTop().token
	ref := m.peekTop().ref

	m = drive(m, keyName(tea.KeyEscape)) // pop the loading peek
	if m.overlay != overlayNone || len(m.peeks) != 0 {
		t.Fatalf("overlay = %v peeks = %d, want closed", m.overlay, len(m.peeks))
	}

	// The late result finds no token and is dropped without effect.
	m = step(m, peekDetailReadyMsg{Token: token, TypeName: "AWS::EC2::Subnet", Ref: ref, JSON: subnetDetailJSON})
	if len(m.peeks) != 0 || m.overlay != overlayNone {
		t.Fatal("late peek result must be dropped")
	}
}

func TestPeekErrorRendersInBody(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m = drive(m, keyName(tea.KeyEnter))

	m = step(m, peekDetailReadyMsg{Token: m.peekTop().token, TypeName: "AWS::EC2::Subnet",
		Ref: m.peekTop().ref, Err: errStub("not found")})

	if m.overlay != overlayPeek {
		t.Fatalf("overlay = %v, want peek (error renders in-body)", m.overlay)
	}
	if got := frame(m); !strings.Contains(got, "could not load resource detail") {
		t.Fatalf("frame missing peek error:\n%s", got)
	}
}

func TestPeekChainsAndEscUnwindsOneLevel(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345", subnetDetailJSON)
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::VPC", "vpc-9", `{"VpcId":"vpc-9"}`)

	m = drive(m, keyName(tea.KeyEnter)) // peek 1: the subnet
	m = drive(m, hotkey('o'))           // chain: the subnet's own references
	if m.overlay != overlayRelated || m.related.src.typeName != "AWS::EC2::Subnet" {
		t.Fatalf("overlay = %v src = %q, want related refs of the peeked subnet", m.overlay, m.related.src.typeName)
	}
	// rows (catalog path order): Ipv4IpamPoolId.. only VpcId is populated.
	if len(m.related.rows) != 1 || m.related.rows[0].Target != "AWS::EC2::VPC" {
		t.Fatalf("rows = %+v, want the subnet's VpcId ref", m.related.rows)
	}

	m = drive(m, keyName(tea.KeyEnter)) // peek 2: the VPC
	if m.overlay != overlayPeek || len(m.peeks) != 2 {
		t.Fatalf("overlay = %v peeks = %d, want chained peek", m.overlay, len(m.peeks))
	}
	if got := frame(m); !strings.Contains(got, "peek 2 · AWS::EC2::VPC") {
		t.Fatalf("frame missing chained breadcrumb:\n%s", got)
	}

	m = drive(m, keyName(tea.KeyEscape)) // unwind to peek 1
	if m.overlay != overlayPeek || len(m.peeks) != 1 {
		t.Fatalf("after esc: overlay = %v peeks = %d, want one peek", m.overlay, len(m.peeks))
	}
	if got := frame(m); !strings.Contains(got, "peek 1 · AWS::EC2::Subnet") {
		t.Fatalf("frame should show the subnet peek again:\n%s", got)
	}

	m = drive(m, keyName(tea.KeyEscape)) // unwind to the unchanged browse list
	if m.overlay != overlayNone || m.state != screenResourceList {
		t.Fatalf("after final esc: overlay = %v state = %v, want the list", m.overlay, m.state)
	}
}

func TestRelatedEscReturnsToPeekWhenChained(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345", subnetDetailJSON)

	m = drive(m, keyName(tea.KeyEnter), hotkey('o'), keyName(tea.KeyEscape))

	if m.overlay != overlayPeek || len(m.peeks) != 1 {
		t.Fatalf("overlay = %v peeks = %d, want the peek restored", m.overlay, len(m.peeks))
	}
}

// ---- breadcrumb derivation (crumbs are derived per frame, never stored) ----

// flatFrame renders the frame with runs of whitespace collapsed, so crumb
// assertions are independent of crumb-style padding and column alignment.
func flatFrame(m model) string {
	return strings.Join(strings.Fields(frame(m)), " ")
}

func TestBreadcrumbsRelatedReplacesYamlOverDetail(t *testing.T) {
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
	m = drive(m, keyName(tea.KeyEnter)) // open the detail view
	if got := flatFrame(m); !strings.Contains(got, "<AWS::EC2::Instance> <yaml>") {
		t.Fatalf("detail crumbs missing <yaml>:\n%s", got)
	}

	m = drive(m, hotkey('o'))

	got := flatFrame(m)
	if !strings.Contains(got, "<AWS::EC2::Instance> <related>") {
		t.Fatalf("related crumb should replace <yaml>:\n%s", got)
	}
	if strings.Contains(got, "<yaml>") {
		t.Fatalf("<yaml> crumb must not survive under the related modal:\n%s", got)
	}
}

func TestBreadcrumbsPeekChainReplacesRightmostTypeCrumb(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345", subnetDetailJSON)
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::VPC", "vpc-9", `{"VpcId":"vpc-9"}`)

	m = drive(m, keyName(tea.KeyEnter)) // peek 1: the subnet
	got := flatFrame(m)
	if !strings.Contains(got, "<AWS::EC2::Instance> <peek> <AWS::EC2::Subnet>") {
		t.Fatalf("peek crumbs: want type › peek › peeked type:\n%s", got)
	}
	if strings.Contains(got, "<related>") {
		t.Fatalf("<peek> should replace <related>:\n%s", got)
	}

	m = drive(m, hotkey('o')) // chained related modal over the peek
	if got := flatFrame(m); !strings.Contains(got, "<peek> <AWS::EC2::Subnet> <related>") {
		t.Fatalf("chained modal should append <related> after the peek crumbs:\n%s", got)
	}

	m = drive(m, keyName(tea.KeyEnter)) // peek 2: the VPC replaces the rightmost type crumb
	got = flatFrame(m)
	if !strings.Contains(got, "<AWS::EC2::Instance> <peek> <AWS::EC2::VPC>") {
		t.Fatalf("chained peek should replace the rightmost type crumb:\n%s", got)
	}
	if strings.Contains(got, "<AWS::EC2::Subnet>") {
		t.Fatalf("the previous peek's type crumb must be replaced, not extended:\n%s", got)
	}

	m = drive(m, keyName(tea.KeyEscape)) // unwind to peek 1: the subnet crumb returns
	if got := flatFrame(m); !strings.Contains(got, "<peek> <AWS::EC2::Subnet>") {
		t.Fatalf("esc should restore the previous peek's crumb:\n%s", got)
	}
}

func TestBreadcrumbsPeekUsesConfiguredAlias(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m.contexts.Index.ResourceTypeAliases["subnet"] = "AWS::EC2::Subnet"
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::EC2::Subnet", "subnet-12345", subnetDetailJSON)

	m = drive(m, keyName(tea.KeyEnter))

	if got := flatFrame(m); !strings.Contains(got, "<peek> <subnet>") {
		t.Fatalf("peeked-type crumb should use the configured alias:\n%s", got)
	}
}

// TestPeekFromDerivedArnReference covers the arn-derivation jump: the modal
// row for HostResourceGroupArn shows the DERIVED identifier ("web-group",
// not the raw ARN), and enter peeks AWS::ResourceGroups::Group BY that
// derived identifier in the row's origin scope.
func TestPeekFromDerivedArnReference(t *testing.T) {
	m := relatedOpenOnInstance(t)
	m.related.tbl.SetCursor(0) // HostResourceGroupArn: jumpable via derivation
	m.fetch.Store(m.browseScope().CacheKey(), "AWS::ResourceGroups::Group", "web-group", `{"Name":"web-group"}`)

	if got := flatFrame(m); !strings.Contains(got, "web-group") || strings.Contains(got, "arn:aws:resource-groups") {
		t.Fatalf("modal should show the derived identifier, not the raw ARN:\n%s", got)
	}

	m = drive(m, keyName(tea.KeyEnter))

	if m.overlay != overlayPeek || len(m.peeks) != 1 {
		t.Fatalf("overlay = %v peeks = %d, want one peek", m.overlay, len(m.peeks))
	}
	top := m.peekTop()
	if top.typeName != "AWS::ResourceGroups::Group" || top.ref.Identifier != "web-group" {
		t.Fatalf("peek target = %s %q, want the DERIVED group identifier", top.typeName, top.ref.Identifier)
	}
	if !top.detail.Loaded() {
		t.Fatal("peek should load from the cache keyed by the derived identifier")
	}
}
