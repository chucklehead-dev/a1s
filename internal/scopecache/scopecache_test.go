package scopecache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAccountRolesRoundTripWithFingerprint(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	want := []AccountRole{{AccountID: "111122223333", AccountName: "Prod", RoleName: "Admin"}}
	if err := c.PutAccountRoles("corp-sso", "fp1", want); err != nil {
		t.Fatal(err)
	}
	got, ok := c.GetAccountRoles("corp-sso", "fp1")
	if !ok || len(got) != 1 || got[0].RoleName != "Admin" {
		t.Fatalf("account roles round-trip = %v ok=%v", got, ok)
	}
	if _, ok := c.GetAccountRoles("corp-sso", "fp2"); ok {
		t.Fatal("fingerprint mismatch should miss")
	}
	if _, ok := c.GetAccountRoles("other-sso", "fp1"); ok {
		t.Fatal("different SSO context should miss")
	}
}

func TestCredentialRegionsRoundTripWithFingerprint(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	want := []Region{
		{Name: "us-east-1", OptStatus: "ENABLED_BY_DEFAULT"},
		{Name: "eu-south-1", OptStatus: "ENABLED"},
	}
	if err := c.PutCredentialRegions("prod-admin", "fp1", want); err != nil {
		t.Fatal(err)
	}
	got, ok := c.GetCredentialRegions("prod-admin", "fp1")
	if !ok || len(got) != 2 || got[1].Name != "eu-south-1" {
		t.Fatalf("credential regions round-trip = %v ok=%v", got, ok)
	}
	if _, ok := c.GetCredentialRegions("prod-admin", "fp2"); ok {
		t.Fatal("fingerprint mismatch should miss")
	}
	if _, ok := c.GetCredentialRegions("other-credential", "fp1"); ok {
		t.Fatal("different credential context should miss")
	}
}

func TestGlobalTypesRoundTrip(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.PutGlobalTypes([]string{"AWS::S3::Bucket", "AWS::SQS::Queue"}); err != nil {
		t.Fatal(err)
	}
	got, ok := c.GetGlobalTypes()
	if !ok || len(got) != 2 || got[0] != "AWS::S3::Bucket" {
		t.Fatalf("global types round-trip = %v ok=%v", got, ok)
	}
}

func TestTypesRoundTripKeyedByAccountThenRegion(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.PutTypes("111122223333", "us-east-1", []string{"AWS::S3::Bucket", "AWS::SQS::Queue"}); err != nil {
		t.Fatal(err)
	}
	got, ok := c.GetTypes("111122223333", "us-east-1")
	if !ok || len(got) != 2 {
		t.Fatalf("types round-trip miss/short: ok=%v got=%v", ok, got)
	}
	// Same account, different region → miss.
	if _, ok := c.GetTypes("111122223333", "eu-west-1"); ok {
		t.Error("types for a different region should miss")
	}
	// Different account, same region → miss.
	if _, ok := c.GetTypes("999988887777", "us-east-1"); ok {
		t.Error("types for a different account should miss")
	}
}

func TestStaleIsMiss(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return base }
	if err := c.PutCredentialRegions("cred", "fp", []Region{{Name: "us-east-1"}}); err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return base.Add(30 * time.Minute) }
	if _, ok := c.GetCredentialRegions("cred", "fp"); !ok {
		t.Error("within TTL should hit")
	}
	c.now = func() time.Time { return base.Add(2 * time.Hour) }
	if _, ok := c.GetCredentialRegions("cred", "fp"); ok {
		t.Error("past TTL should miss")
	}
}

func TestPathLayoutKeyedByAccountThenRegion(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.PutAccountRoles("corp:sso", "fp", []AccountRole{{AccountID: "111", RoleName: "Admin"}})
	_ = c.PutCredentialRegions("prod/admin", "fp", []Region{{Name: "us-east-1"}})
	_ = c.PutGlobalTypes([]string{"AWS::S3::Bucket"})
	_ = c.PutTypes("111122223333", "us-east-1", []string{"AWS::S3::Bucket"})
	if _, err := os.Stat(filepath.Join(dir, "scope", "sso", "corp_sso", "account_roles.json")); err != nil {
		t.Errorf("account roles path layout wrong: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "scope", "credentials", "prod_admin", "regions.json")); err != nil {
		t.Errorf("credential regions path layout wrong: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "scope", "types.json")); err != nil {
		t.Errorf("global types path layout wrong: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "scope", "111122223333", "us-east-1", "types.json")); err != nil {
		t.Errorf("types path layout wrong (account/region): %v", err)
	}
}

func TestNilCacheSafe(t *testing.T) {
	var c *Cache
	if _, ok := c.GetAccountRoles("sso", "fp"); ok {
		t.Error("nil GetAccountRoles must miss")
	}
	if _, ok := c.GetCredentialRegions("cred", "fp"); ok {
		t.Error("nil GetCredentialRegions must miss")
	}
	if _, ok := c.GetGlobalTypes(); ok {
		t.Error("nil GetGlobalTypes must miss")
	}
	if _, ok := c.GetTypes("a", "r"); ok {
		t.Error("nil GetTypes must miss")
	}
	if err := c.PutAccountRoles("sso", "fp", []AccountRole{{AccountID: "a", RoleName: "r"}}); err != nil {
		t.Errorf("nil PutAccountRoles must be a no-op: %v", err)
	}
	if err := c.PutCredentialRegions("cred", "fp", []Region{{Name: "r"}}); err != nil {
		t.Errorf("nil PutCredentialRegions must be a no-op: %v", err)
	}
	if err := c.PutGlobalTypes([]string{"x"}); err != nil {
		t.Errorf("nil PutGlobalTypes must be a no-op: %v", err)
	}
	if err := c.PutTypes("a", "r", []string{"x"}); err != nil {
		t.Errorf("nil PutTypes must be a no-op: %v", err)
	}
	if err := c.DeleteAccountRoles("sso"); err != nil {
		t.Errorf("nil DeleteAccountRoles must be a no-op: %v", err)
	}
	if err := c.DeleteCredentialRegions("cred"); err != nil {
		t.Errorf("nil DeleteCredentialRegions must be a no-op: %v", err)
	}
}

func TestDeleteHelpersRemoveEntries(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.PutAccountRoles("sso", "fp", []AccountRole{{AccountID: "111", RoleName: "Admin"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.PutCredentialRegions("cred", "fp", []Region{{Name: "us-east-1"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteAccountRoles("sso"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteCredentialRegions("cred"); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.GetAccountRoles("sso", "fp"); ok {
		t.Fatal("deleted account roles should miss")
	}
	if _, ok := c.GetCredentialRegions("cred", "fp"); ok {
		t.Fatal("deleted credential regions should miss")
	}
}

func TestCorruptIsMiss(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	p := c.typesPath("acct", "us-east-1")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("nope{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.GetTypes("acct", "us-east-1"); ok {
		t.Error("corrupt entry should miss")
	}
}
