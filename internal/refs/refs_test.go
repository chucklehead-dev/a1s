package refs

import "testing"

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

// TestSecondaryKeyRelation pins the conservative side: RoleArn references
// IAM::Role, whose CloudControl primary identifier is RoleName — an ARN
// value cannot fetch it, so the entry must NOT be jumpable.
func TestSecondaryKeyRelation(t *testing.T) {
	for _, ref := range ForType("AWS::AIOps::InvestigationGroup") {
		if ref.Path != "/properties/RoleArn" {
			continue
		}
		if ref.Target != "AWS::IAM::Role" {
			t.Fatalf("RoleArn target = %q, want AWS::IAM::Role", ref.Target)
		}
		if ref.Jumpable {
			t.Error("RoleArn -> IAM::Role must not be jumpable (primary identifier is RoleName)")
		}
		return
	}
	t.Fatal("RoleArn ref missing for AWS::AIOps::InvestigationGroup")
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
