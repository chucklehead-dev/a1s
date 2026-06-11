package refs

import (
	"strings"
	"testing"
)

func TestCatalogParses(t *testing.T) {
	if Types() < 1000 {
		t.Fatalf("embedded catalog suspiciously small: %d source types", Types())
	}
}

// TestKnownRelation pins the worked example from the feature spec: the
// ApiGateway RestApi endpoint configuration references VPC endpoints by
// their primary identifier (an authoritative AWS relationshipRef), so the
// entry must be jumpable.
func TestKnownRelation(t *testing.T) {
	refs := ForType("AWS::ApiGateway::RestApi")
	if len(refs) == 0 {
		t.Fatal("no refs for AWS::ApiGateway::RestApi")
	}
	var found *Ref
	for i := range refs {
		if refs[i].Path == "/properties/EndpointConfiguration/VpcEndpointIds" {
			found = &refs[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("VpcEndpointIds ref missing; have %+v", refs)
	}
	if found.Target != "AWS::EC2::VPCEndpoint" {
		t.Errorf("target = %q, want AWS::EC2::VPCEndpoint", found.Target)
	}
	if found.TargetPath != "/properties/Id" {
		t.Errorf("targetPath = %q, want /properties/Id", found.TargetPath)
	}
	if !found.Jumpable {
		t.Error("VpcEndpointIds -> VPCEndpoint should be jumpable (targetPath is the primary identifier)")
	}
}

// TestDerivedRelation pins the derivation contract: RoleArn references
// IAM::Role, whose CloudControl primary identifier is RoleName — the raw ARN
// cannot fetch it, but IAM's verified ARN format carries the role name as
// the final resource segment, so the entry is jumpable WITH the
// arn-final-segment recipe (applied per value at extraction).
func TestDerivedRelation(t *testing.T) {
	for _, ref := range ForType("AWS::AIOps::InvestigationGroup") {
		if ref.Path != "/properties/RoleArn" {
			continue
		}
		if ref.Target != "AWS::IAM::Role" {
			t.Fatalf("RoleArn target = %q, want AWS::IAM::Role", ref.Target)
		}
		if !ref.Jumpable || ref.Derive != DeriveARNFinalSegment {
			t.Errorf("RoleArn -> IAM::Role = %+v, want jumpable with the arn-final-segment recipe", ref)
		}
		if ref.TargetPath != "/properties/RoleName" {
			t.Errorf("RoleArn targetPath = %q, want /properties/RoleName", ref.TargetPath)
		}
		return
	}
	t.Fatal("RoleArn ref missing for AWS::AIOps::InvestigationGroup")
}

// TestSecondaryKeyRelation pins the conservative side that REMAINS: a
// Lambda function ARN can carry an alias/version qualifier, so
// Lambda::Function is deliberately not on the derivation allowlist and
// FunctionArn-shaped references stay secondary keys.
func TestSecondaryKeyRelation(t *testing.T) {
	found := false
	for _, tn := range catalogTypeNames() {
		for _, ref := range ForType(tn) {
			if ref.Target != "AWS::Lambda::Function" || identifierLeafKind(ref.Path) != "arn" {
				continue
			}
			found = true
			if ref.Jumpable || ref.Derive != "" {
				t.Errorf("%s %s: Lambda function ARN refs must stay secondary (qualifier ambiguity), got %+v", tn, ref.Path, ref)
			}
		}
	}
	if !found {
		t.Fatal("no Lambda::Function arn-shaped refs in the catalog; pick a new excluded example")
	}
}

// identifierLeafKind mirrors the generator's suffix classification for test
// assertions.
func identifierLeafKind(path string) string {
	leaf := strings.ToLower(path[strings.LastIndexByte(path, '/')+1:])
	for _, s := range []struct{ suffix, kind string }{
		{"arns", "arn"}, {"arn", "arn"},
		{"ids", "id"}, {"id", "id"},
		{"names", "name"}, {"name", "name"},
	} {
		if strings.HasSuffix(leaf, s.suffix) {
			return s.kind
		}
	}
	return ""
}

func TestForTypeUnknown(t *testing.T) {
	if got := ForType("AWS::Nope::Nothing"); got != nil {
		t.Fatalf("unknown type returned %v", got)
	}
}

func TestRefsSortedByPath(t *testing.T) {
	for _, tn := range []string{"AWS::ApiGateway::RestApi", "AWS::EC2::VPCEndpoint", "AWS::APS::Scraper"} {
		refs := ForType(tn)
		for i := 1; i < len(refs); i++ {
			if refs[i-1].Path >= refs[i].Path {
				t.Errorf("%s refs not strictly path-sorted: %q >= %q", tn, refs[i-1].Path, refs[i].Path)
			}
		}
	}
}
