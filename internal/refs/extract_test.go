package refs

import (
	"reflect"
	"testing"
)

var extractCatalog = []Ref{
	{Path: "/properties/SubnetId", Target: "AWS::EC2::Subnet", TargetPath: "/properties/SubnetId", Jumpable: true},
	{Path: "/properties/SecurityGroupIds", Target: "AWS::EC2::SecurityGroup", Jumpable: true},
	// secondary key: the value is a Role Arn, but the catalog pinned the
	// matched field (/properties/Arn) so a list-scan fallback is possible.
	{Path: "/properties/RoleArn", Target: "AWS::IAM::Role", TargetPath: "/properties/Arn"},
	{Path: "/properties/Nested/Deep/KmsKeyId", Target: "AWS::KMS::Key", Jumpable: true},
	{Path: "/properties/Items/*/QueueUrl", Target: "AWS::SQS::Queue", Jumpable: true},
}

func TestExtractScalarAndNested(t *testing.T) {
	got := Extract(extractCatalog, `{
		"SubnetId": "subnet-1",
		"Nested": {"Deep": {"KmsKeyId": "key-9"}},
		"RoleArn": "arn:aws:iam::1:role/r"
	}`)
	exp := []Populated{
		{Field: "SubnetId", Target: "AWS::EC2::Subnet", Value: "subnet-1", Jumpable: true, TargetPath: "/properties/SubnetId"},
		{Field: "RoleArn", Target: "AWS::IAM::Role", Value: "arn:aws:iam::1:role/r", TargetPath: "/properties/Arn"},
		{Field: "Nested/Deep/KmsKeyId", Target: "AWS::KMS::Key", Value: "key-9", Jumpable: true},
	}
	if !reflect.DeepEqual(got, exp) {
		t.Fatalf("got %+v\nwant %+v", got, exp)
	}
}

func TestExtractScalarArrayFanOut(t *testing.T) {
	got := Extract(extractCatalog, `{"SecurityGroupIds": ["sg-1", "sg-2", "sg-3"]}`)
	exp := []Populated{
		{Field: "SecurityGroupIds[0]", Target: "AWS::EC2::SecurityGroup", Value: "sg-1", Jumpable: true},
		{Field: "SecurityGroupIds[1]", Target: "AWS::EC2::SecurityGroup", Value: "sg-2", Jumpable: true},
		{Field: "SecurityGroupIds[2]", Target: "AWS::EC2::SecurityGroup", Value: "sg-3", Jumpable: true},
	}
	if !reflect.DeepEqual(got, exp) {
		t.Fatalf("got %+v\nwant %+v", got, exp)
	}
}

func TestExtractObjectArrayFanOut(t *testing.T) {
	got := Extract(extractCatalog, `{"Items": [
		{"QueueUrl": "https://q/1"},
		{"Other": "x"},
		{"QueueUrl": "https://q/3"}
	]}`)
	exp := []Populated{
		{Field: "Items[0]/QueueUrl", Target: "AWS::SQS::Queue", Value: "https://q/1", Jumpable: true},
		{Field: "Items[2]/QueueUrl", Target: "AWS::SQS::Queue", Value: "https://q/3", Jumpable: true},
	}
	if !reflect.DeepEqual(got, exp) {
		t.Fatalf("got %+v\nwant %+v", got, exp)
	}
}

func TestExtractEmptyAndUnpopulated(t *testing.T) {
	for name, doc := range map[string]string{
		"empty document":   ``,
		"whitespace":       `   `,
		"invalid JSON":     `{`,
		"no matches":       `{"InstanceId": "i-1"}`,
		"empty string":     `{"SubnetId": ""}`,
		"null value":       `{"SubnetId": null}`,
		"numeric value":    `{"SubnetId": 7}`,
		"object at leaf":   `{"SubnetId": {"Ref": "x"}}`,
		"array at *":       `{"Items": "not-an-array"}`,
		"object at scalar": `{"SecurityGroupIds": {"a": 1}}`,
	} {
		if got := Extract(extractCatalog, doc); len(got) != 0 {
			t.Errorf("%s: got %+v, want none", name, got)
		}
	}
}

func TestExtractSecondaryKeyPreserved(t *testing.T) {
	got := Extract(extractCatalog, `{"RoleArn": "arn:aws:iam::1:role/r"}`)
	if len(got) != 1 || got[0].Jumpable {
		t.Fatalf("got %+v, want one non-jumpable row", got)
	}
	// The matched field is carried through for a list-scan fallback.
	if field, ok := got[0].SecondaryKeyField(); !ok || field != "Arn" {
		t.Fatalf("SecondaryKeyField = %q,%v, want Arn,true", field, ok)
	}
}

func TestSecondaryKeyField(t *testing.T) {
	cases := []struct {
		name      string
		row       Populated
		wantField string
		wantOK    bool
	}{
		{"jumpable rows have no scan field", Populated{Jumpable: true, TargetPath: "/properties/Id"}, "", false},
		{"secondary key with pinned field", Populated{TargetPath: "/properties/GroupId"}, "GroupId", true},
		{"secondary key without a pinned field", Populated{TargetPath: ""}, "", false},
		{"path with no slash", Populated{TargetPath: "GroupId"}, "GroupId", true},
		{"trailing slash yields no field", Populated{TargetPath: "/properties/"}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			field, ok := c.row.SecondaryKeyField()
			if field != c.wantField || ok != c.wantOK {
				t.Fatalf("SecondaryKeyField = %q,%v, want %q,%v", field, ok, c.wantField, c.wantOK)
			}
		})
	}
}

func TestExtractNilCatalog(t *testing.T) {
	if got := Extract(nil, `{"SubnetId":"subnet-1"}`); got != nil {
		t.Fatalf("got %+v, want nil", got)
	}
}

func TestExtractDerivesArnReference(t *testing.T) {
	deriveCatalog := []Ref{
		{Path: "/properties/RoleArn", Target: "AWS::IAM::Role",
			TargetPath: "/properties/RoleName", Jumpable: true, Derive: DeriveARNFinalSegment},
	}
	got := Extract(deriveCatalog, `{"RoleArn": "arn:aws:iam::111111111111:role/service-role/AdminRole"}`)
	exp := []Populated{{Field: "RoleArn", Target: "AWS::IAM::Role", Value: "AdminRole", Jumpable: true, TargetPath: "/properties/RoleName"}}
	if !reflect.DeepEqual(got, exp) {
		t.Fatalf("got %+v\nwant %+v", got, exp)
	}

	// An underivable (non-ARN) value keeps the raw value and demotes to a
	// secondary key.
	got = Extract(deriveCatalog, `{"RoleArn": "just-a-name"}`)
	exp = []Populated{{Field: "RoleArn", Target: "AWS::IAM::Role", Value: "just-a-name", Jumpable: false, TargetPath: "/properties/RoleName"}}
	if !reflect.DeepEqual(got, exp) {
		t.Fatalf("underivable: got %+v\nwant %+v", got, exp)
	}
}
