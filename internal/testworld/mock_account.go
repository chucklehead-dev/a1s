package testworld

// account:ListRegions modeling for the mock.
//
// The Account service speaks restJson1 (like sso-oidc and sso): operations
// are identified by URL path, and wire keys are the smithy model's camelCase
// member names, NOT the generated Go structs' PascalCase field names. The
// generated accounttypes.Region struct cannot be json.Marshal'ed directly;
// responses are BUILT from those structs and hand-mapped to the wire's
// camelCase keys right beside each field read — every key below exists in
// the corresponding generated type. The real account.Client round-trip in
// mock_test.go is the fidelity gate.
//
// The app calls ListRegions with RegionOptStatusContains (ENABLED,
// ENABLED_BY_DEFAULT) and MaxResults 50. The filter is ignored here —
// every served region is ENABLED_BY_DEFAULT, so it is a no-op for all
// current scenarios. MaxResults / NextToken pagination is supported.

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	accounttypes "github.com/aws/aws-sdk-go-v2/service/account/types"
)

// accountFixtureRegions are the photogenic region names the mock serves for
// ListRegions, replacing the tests/vhs/account-mock.js node sidecar. The
// list matches the sidecar's payload so all existing recordings remain valid.
var accountFixtureRegions = []string{
	"ap-northeast-1",
	"ap-southeast-2",
	"ca-central-1",
	"eu-central-1",
	"eu-west-1",
	"us-east-1",
	"us-east-2",
	"us-west-2",
}

func (s *MockServer) listRegions(w http.ResponseWriter, params map[string]any) (int, string) {
	// Serve the photogenic fixture list, supplemented with any world-specific
	// regions that aren't already in it. Deduplication keeps the list clean.
	seen := map[string]bool{}
	for _, r := range accountFixtureRegions {
		seen[r] = true
	}
	names := append([]string(nil), accountFixtureRegions...)
	for _, r := range s.world.Regions {
		if !seen[r] {
			seen[r] = true
			names = append(names, r)
		}
	}

	// Build the wire slice from the generated accounttypes.Region struct so
	// every field name and OptStatus enum value are taken from the smithy
	// model. Keys are hand-mapped to the wire's camelCase names beside each
	// field read, mirroring the pattern in mock_sso.go.
	wire := make([]map[string]any, 0, len(names))
	for _, name := range names {
		r := accounttypes.Region{
			RegionName:      aws.String(name),
			RegionOptStatus: accounttypes.RegionOptStatusEnabledByDefault,
		}
		wire = append(wire, map[string]any{
			"RegionName":      aws.ToString(r.RegionName),
			"RegionOptStatus": string(r.RegionOptStatus),
		})
	}

	// Honour MaxResults / NextToken pagination (the app issues MaxResults=50
	// so the full fixture list fits on one page; multi-page is exercised in
	// the round-trip test via the real SDK client).
	maxResults := 0
	if mr, ok := params["MaxResults"]; ok {
		if v, ok := mr.(float64); ok && v > 0 {
			maxResults = int(v)
		}
	}

	start := 0
	if tok := valueString(params, "NextToken"); tok != "" {
		if !strings.HasPrefix(tok, "account-page-") {
			writeRestJSONError(w, http.StatusBadRequest, "ValidationException", "invalid pagination token")
			return http.StatusBadRequest, "ListRegions invalid token"
		}
		offset, err := strconv.Atoi(strings.TrimPrefix(tok, "account-page-"))
		if err != nil || offset < 0 || offset > len(wire) {
			writeRestJSONError(w, http.StatusBadRequest, "ValidationException", "invalid pagination token offset")
			return http.StatusBadRequest, "ListRegions invalid token offset"
		}
		start = offset
	}

	end := len(wire)
	if maxResults > 0 && start+maxResults < end {
		end = start + maxResults
	}

	page := wire[start:end]
	body := map[string]any{"Regions": page}
	if end < len(wire) {
		body["NextToken"] = fmt.Sprintf("account-page-%d", end)
	}
	writeRestJSON(w, body)
	return http.StatusOK, ""
}
