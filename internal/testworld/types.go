// Package testworld builds deterministic AWS-like worlds for hermetic SDK and
// terminal tests. It is test infrastructure: generated worlds are intentionally
// small, realistic enough to exercise a1s behavior, and biased toward resources
// whose CloudFormation schemas are easy for terminal tests to handle.
package testworld

import "encoding/json"

const (
	ProfileListBasic      = "list-basic"
	ProfileDetailHeavy    = "detail-heavy"
	ProfileColumnsSchema  = "columns-schema"
	ProfileGroupErrors    = "group-errors"
	ProfilePromptAliases  = "prompt-aliases"
	ProfileResizeOverlay  = "resize-overlay"
	ProfileExportPrefetch = "export-prefetch"
	ProfileMutationCancel = "mutation-cancel"
)

var Profiles = []string{
	ProfileListBasic,
	ProfileDetailHeavy,
	ProfileColumnsSchema,
	ProfileGroupErrors,
	ProfilePromptAliases,
	ProfileResizeOverlay,
	ProfileExportPrefetch,
	ProfileMutationCancel,
}

type CorpusType struct {
	TypeName             string          `json:"typeName"`
	Schema               json.RawMessage `json:"schema"`
	ProvisioningType     string          `json:"provisioningType"`
	PrimaryIdentifier    []string        `json:"primaryIdentifier,omitempty"`
	ReadOnlyProperties   []string        `json:"readOnlyProperties,omitempty"`
	CreateOnlyProperties []string        `json:"createOnlyProperties,omitempty"`
	Properties           map[string]any  `json:"properties,omitempty"`
	Definitions          map[string]any  `json:"definitions,omitempty"`
	Handlers             map[string]any  `json:"handlers,omitempty"`
	SourceFile           string          `json:"sourceFile,omitempty"`
}

type World struct {
	Seed          int64           `json:"seed"`
	SwarmProfile  string          `json:"swarmProfile"`
	Accounts      []Account       `json:"accounts"`
	Regions       []string        `json:"regions"`
	ResourceTypes []ResourceType  `json:"resourceTypes"`
	Schemas       []SchemaFixture `json:"schemas"`
	ListResources []ListPage      `json:"listResources"`
	Details       []Detail        `json:"details"`
	Errors        []MockError     `json:"errors,omitempty"`
	Config        ConfigFiles     `json:"config"`
	AWSMock       AWSMock         `json:"awsMock"`
	Oracle        Oracle          `json:"oracle"`
}

type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ResourceType struct {
	TypeName string `json:"typeName"`
	Alias    string `json:"alias,omitempty"`
}

type SchemaFixture struct {
	TypeName         string `json:"type"`
	ProvisioningType string `json:"provisioning"`
	Schema           string `json:"schema"`
}

type ListPage struct {
	Scope         string     `json:"scope"`
	AccountID     string     `json:"accountId"`
	Region        string     `json:"region"`
	TypeName      string     `json:"type"`
	PageToken     string     `json:"pageToken"`
	NextPageToken string     `json:"nextPageToken,omitempty"`
	Resources     []Resource `json:"resources"`
}

type Resource struct {
	Identifier string `json:"identifier"`
	Properties string `json:"properties"`
}

type Detail struct {
	Scope      string `json:"scope"`
	AccountID  string `json:"accountId"`
	Region     string `json:"region"`
	TypeName   string `json:"type"`
	Identifier string `json:"identifier"`
	Properties string `json:"properties"`
}

type MockError struct {
	Service   string `json:"service"`
	Operation string `json:"operation"`
	Scope     string `json:"scope,omitempty"`
	Region    string `json:"region,omitempty"`
	TypeName  string `json:"type,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Status    int    `json:"status"`
}

type ConfigFiles struct {
	ConfigYAML      string `json:"configYaml"`
	CredentialsYAML string `json:"credentialsYaml"`
	AWSConfig       string `json:"awsConfig"`
	AWSCredentials  string `json:"awsCredentials"`
}

type AWSMock struct {
	RequireSignedRequests bool           `json:"requireSignedRequests"`
	AllowedServices       []string       `json:"allowedServices"`
	ExpectedCalls         []ExpectedCall `json:"expectedCalls"`
}

type ExpectedCall struct {
	Service   string `json:"service"`
	Operation string `json:"operation"`
	Min       int    `json:"min"`
	Max       int    `json:"max,omitempty"`
}

type Oracle struct {
	ActiveScope      string              `json:"activeScope"`
	ActiveScopeKind  string              `json:"activeScopeKind"`
	ActiveType       string              `json:"activeType"`
	ExpectedColumns  []string            `json:"expectedColumns"`
	Identifiers      []string            `json:"identifiers"`
	IdentifiersByKey map[string][]string `json:"identifiersByKey"`
	DetailKeys       map[string][]string `json:"detailKeys"`
	Aliases          map[string]string   `json:"aliases"`
}

type CallRecord struct {
	Timestamp            string         `json:"timestamp"`
	Method               string         `json:"method"`
	Path                 string         `json:"path"`
	Service              string         `json:"service"`
	Operation            string         `json:"operation"`
	Region               string         `json:"region,omitempty"`
	SigningName          string         `json:"signingName,omitempty"`
	AuthorizationPresent bool           `json:"authorizationPresent"`
	Request              map[string]any `json:"request,omitempty"`
	Matched              bool           `json:"matched"`
	Status               int            `json:"status"`
	Error                string         `json:"error,omitempty"`
}

type CallReport struct {
	Observed           map[string]int `json:"observed"`
	Missing            []ExpectedCall `json:"missing,omitempty"`
	UnexpectedServices []string       `json:"unexpectedServices,omitempty"`
	Unmatched          []CallRecord   `json:"unmatched,omitempty"`
	Calls              []CallRecord   `json:"calls"`
}
