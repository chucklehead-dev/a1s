package testworld

// SSO device-auth (sso-oidc) and portal (sso) modeling for the mock.
//
// Both services speak restJson1: operations are identified by URL PATH (not
// X-Amz-Target or a SigV4 credential scope — OIDC calls are anonymous and
// portal calls authenticate with a bearer-token header), and wire keys are
// the smithy model's camelCase member names, NOT the generated Go structs'
// PascalCase field names. The generated Output structs therefore cannot be
// json.Marshal'ed directly; responses are BUILT from those structs (field
// names, integer-seconds semantics, token types) and hand-mapped to the
// camelCase wire keys right beside each field read — every key below exists
// in the corresponding generated type. The real ssooidc/sso client
// round-trips in mock_test.go are the fidelity gate.

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/aws/aws-sdk-go-v2/aws"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/sso/types"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	ssooidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"
)

// ssoBearerTokenHeader is the sso portal's bearer-token binding (the
// generated serializer's locationName for AccessToken).
const ssoBearerTokenHeader = "X-Amz-Sso_bearer_token"

// ssoMockRoleNames are the roles every mock account exposes — recognizable
// AWS managed-policy names so SSO role pickers in recordings read realistic.
// Three roles so a paginated world (SSOPageSize 2) genuinely chains the role
// listing across pages.
var ssoMockRoleNames = []string{"AdministratorAccess", "PowerUserAccess", "ReadOnlyAccess"}

// restRouteForRequest maps restJson1 request paths to (service, operation).
// The paths are the generated serializers' SplitURI values.
func restRouteForRequest(r *http.Request) (string, string, bool) {
	switch r.URL.Path {
	case "/client/register":
		return "ssooidc", "RegisterClient", true
	case "/device_authorization":
		return "ssooidc", "StartDeviceAuthorization", true
	case "/token":
		return "ssooidc", "CreateToken", true
	case "/assignment/accounts":
		return "sso", "ListAccounts", true
	case "/assignment/roles":
		return "sso", "ListAccountRoles", true
	case "/listRegions":
		return "account", "ListRegions", true
	}
	return "", "", false
}

// restParams decodes a restJson1 request: the JSON body (camelCase member
// keys), query-string bindings (ListAccountRoles' account_id), and the SSO
// bearer-token header, flattened into one map for dispatch.
func restParams(r *http.Request, body []byte) map[string]any {
	params := map[string]any{}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &params)
	}
	for key, vals := range r.URL.Query() {
		if len(vals) > 0 {
			params[key] = vals[0]
		}
	}
	if bearer := r.Header.Get(ssoBearerTokenHeader); bearer != "" {
		params[strings.ToLower(ssoBearerTokenHeader)] = bearer
	}
	return params
}

func (s *MockServer) oidcRegisterClient(w http.ResponseWriter, params map[string]any) (int, string) {
	clientName := valueString(params, "clientName")
	if clientName == "" || valueString(params, "clientType") == "" {
		writeRestJSONError(w, http.StatusBadRequest, "InvalidRequestException", "clientName and clientType are required")
		return http.StatusBadRequest, "RegisterClient missing clientName/clientType"
	}
	suffix := deterministicSuffix("register|" + clientName)
	now := time.Now().UTC()
	out := ssooidc.RegisterClientOutput{
		ClientId:              aws.String("mock-client-" + suffix),
		ClientSecret:          aws.String("mock-client-secret-" + strings.ToLower(suffix)),
		ClientIdIssuedAt:      now.Unix(),
		ClientSecretExpiresAt: now.Add(90 * 24 * time.Hour).Unix(),
	}
	writeRestJSON(w, map[string]any{
		"clientId":              aws.ToString(out.ClientId),
		"clientSecret":          aws.ToString(out.ClientSecret),
		"clientIdIssuedAt":      out.ClientIdIssuedAt,
		"clientSecretExpiresAt": out.ClientSecretExpiresAt,
	})
	return http.StatusOK, ""
}

func (s *MockServer) oidcStartDeviceAuthorization(w http.ResponseWriter, params map[string]any) (int, string) {
	clientID := valueString(params, "clientId")
	startURL := valueString(params, "startUrl")
	if clientID == "" || valueString(params, "clientSecret") == "" || startURL == "" {
		writeRestJSONError(w, http.StatusBadRequest, "InvalidRequestException", "clientId, clientSecret, and startUrl are required")
		return http.StatusBadRequest, "StartDeviceAuthorization missing required fields"
	}
	const verificationURI = "https://device.sso.mock.invalid/"
	suffix := deterministicSuffix("device|" + clientID + "|" + startURL)
	userCode := suffix[:4] + "-" + suffix[4:]
	out := ssooidc.StartDeviceAuthorizationOutput{
		DeviceCode:              aws.String("mock-device-code-" + strings.ToLower(suffix)),
		UserCode:                aws.String(userCode),
		VerificationUri:         aws.String(verificationURI),
		VerificationUriComplete: aws.String(verificationURI + "?user_code=" + userCode),
		ExpiresIn:               600, // seconds, per the smithy model
		Interval:                1,   // fast polling keeps recordings snappy
	}
	writeRestJSON(w, map[string]any{
		"deviceCode":              aws.ToString(out.DeviceCode),
		"userCode":                aws.ToString(out.UserCode),
		"verificationUri":         aws.ToString(out.VerificationUri),
		"verificationUriComplete": aws.ToString(out.VerificationUriComplete),
		"expiresIn":               out.ExpiresIn,
		"interval":                out.Interval,
	})
	return http.StatusOK, ""
}

// oidcCreateToken models both grants the app uses: the device-code grant
// (the mock "user" approves instantly — no authorization_pending phase, so
// demo polls succeed on the first try) and the refresh_token grant.
// World.Errors fixtures on (ssooidc, CreateToken) shape auth failures —
// ExpiredTokenException, InvalidGrantException — honoring Times for one-shot
// variants, exactly like the cloudcontrol fixture errors.
func (s *MockServer) oidcCreateToken(w http.ResponseWriter, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("ssooidc", "CreateToken", "", "", ""); ok {
		writeOIDCRestJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	clientID := valueString(params, "clientId")
	if clientID == "" || valueString(params, "clientSecret") == "" {
		writeRestJSONError(w, http.StatusUnauthorized, "InvalidClientException", "clientId and clientSecret are required")
		return http.StatusUnauthorized, "CreateToken missing client registration"
	}
	grantType := valueString(params, "grantType")
	var grantInput string
	switch grantType {
	case "urn:ietf:params:oauth:grant-type:device_code":
		grantInput = valueString(params, "deviceCode")
		if grantInput == "" {
			writeRestJSONError(w, http.StatusBadRequest, "InvalidRequestException", "deviceCode is required for the device_code grant")
			return http.StatusBadRequest, "CreateToken missing deviceCode"
		}
	case "refresh_token":
		grantInput = valueString(params, "refreshToken")
		if grantInput == "" {
			writeRestJSONError(w, http.StatusBadRequest, "InvalidRequestException", "refreshToken is required for the refresh_token grant")
			return http.StatusBadRequest, "CreateToken missing refreshToken"
		}
	default:
		writeRestJSONError(w, http.StatusBadRequest, "UnsupportedGrantTypeException", "grant type is not modeled by this harness")
		return http.StatusBadRequest, "CreateToken unsupported grant " + grantType
	}
	suffix := deterministicSuffix("token|" + clientID + "|" + grantType + "|" + grantInput)
	out := ssooidc.CreateTokenOutput{
		AccessToken:  aws.String("mock-access-token-" + strings.ToLower(suffix)),
		TokenType:    aws.String("Bearer"),
		ExpiresIn:    3600, // seconds, per the smithy model
		RefreshToken: aws.String("mock-refresh-token-" + strings.ToLower(suffix)),
	}
	writeRestJSON(w, map[string]any{
		"accessToken":  aws.ToString(out.AccessToken),
		"tokenType":    aws.ToString(out.TokenType),
		"expiresIn":    out.ExpiresIn,
		"refreshToken": aws.ToString(out.RefreshToken),
	})
	return http.StatusOK, ""
}

func (s *MockServer) ssoListAccounts(w http.ResponseWriter, params map[string]any) (int, string) {
	if status, errText := requireSSOBearer(w, params); errText != "" {
		return status, errText
	}
	wire := make([]map[string]any, 0, len(s.world.Accounts))
	for _, account := range s.world.Accounts {
		info := ssotypes.AccountInfo{
			AccountId:    aws.String(account.ID),
			AccountName:  aws.String(account.Name),
			EmailAddress: aws.String(strings.ToLower(account.Name) + "@mock.invalid"),
		}
		wire = append(wire, map[string]any{
			"accountId":    aws.ToString(info.AccountId),
			"accountName":  aws.ToString(info.AccountName),
			"emailAddress": aws.ToString(info.EmailAddress),
		})
	}
	page, next, errText := s.ssoPage(wire, valueString(params, "next_token"))
	if errText != "" {
		writeRestJSONError(w, http.StatusBadRequest, "InvalidRequestException", errText)
		return http.StatusBadRequest, "ListAccounts " + errText
	}
	body := map[string]any{"accountList": page}
	if next != "" {
		body["nextToken"] = next
	}
	writeRestJSON(w, body)
	return http.StatusOK, ""
}

func (s *MockServer) ssoListAccountRoles(w http.ResponseWriter, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("sso", "ListAccountRoles", "", "", ""); ok {
		// World.Errors fixtures shape portal auth failures (typically
		// UnauthorizedException, status 401) with the same Times semantics
		// as every other fixture error. Modeled — matched; see listResources.
		writeRestJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	if status, errText := requireSSOBearer(w, params); errText != "" {
		return status, errText
	}
	accountID := valueString(params, "account_id")
	// Pass the Accounts slice, not s.world: copying the whole World struct
	// outside mu races with the mutation row rewrites (see worldSnapshot).
	if !worldHasAccount(s.world.Accounts, accountID) {
		writeRestJSONError(w, http.StatusNotFound, "ResourceNotFoundException", "account is not part of this scenario")
		return http.StatusNotFound, "ListAccountRoles unknown account " + accountID
	}
	wire := make([]map[string]any, 0, len(ssoMockRoleNames))
	for _, roleName := range ssoMockRoleNames {
		info := ssotypes.RoleInfo{
			RoleName:  aws.String(roleName),
			AccountId: aws.String(accountID),
		}
		wire = append(wire, map[string]any{
			"roleName":  aws.ToString(info.RoleName),
			"accountId": aws.ToString(info.AccountId),
		})
	}
	page, next, errText := s.ssoPage(wire, valueString(params, "next_token"))
	if errText != "" {
		writeRestJSONError(w, http.StatusBadRequest, "InvalidRequestException", errText)
		return http.StatusBadRequest, "ListAccountRoles " + errText
	}
	body := map[string]any{"roleList": page}
	if next != "" {
		body["nextToken"] = next
	}
	writeRestJSON(w, body)
	return http.StatusOK, ""
}

// ssoPage applies the World.SSOPageSize knob to a portal listing: it slices
// items at the offset the request's next_token query binding encodes (the
// generated serializer's locationName for NextToken) and mints the follow-up
// token when more items remain. A zero page size serves everything at once.
func (s *MockServer) ssoPage(items []map[string]any, token string) ([]map[string]any, string, string) {
	size := s.world.SSOPageSize
	if size <= 0 {
		return items, "", ""
	}
	start := 0
	if token != "" {
		offset, err := strconv.Atoi(strings.TrimPrefix(token, "sso-page-"))
		if err != nil || !strings.HasPrefix(token, "sso-page-") || offset < 0 || offset > len(items) {
			return nil, "", "invalid pagination token " + token
		}
		start = offset
	}
	end := min(start+size, len(items))
	next := ""
	if end < len(items) {
		next = "sso-page-" + strconv.Itoa(end)
	}
	return items[start:end], next, ""
}

func requireSSOBearer(w http.ResponseWriter, params map[string]any) (int, string) {
	if valueString(params, strings.ToLower(ssoBearerTokenHeader)) == "" {
		writeRestJSONError(w, http.StatusUnauthorized, "UnauthorizedException", "missing sso bearer token")
		return http.StatusUnauthorized, "missing sso bearer token"
	}
	return http.StatusOK, ""
}

func worldHasAccount(accounts []Account, accountID string) bool {
	for _, account := range accounts {
		if account.ID == accountID {
			return true
		}
	}
	return false
}

func writeRestJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(value)
}

// writeOIDCRestJSONError renders an sso-oidc exception. The exception TYPE
// rides the X-Amzn-ErrorType header (how the generated restJson1
// deserializer picks the typed error); the body carries the OAuth-style
// members every generated ssooidc exception shares (see
// ssooidctypes.ExpiredTokenException: Error_, Error_description, Message),
// hand-mapped to their wire keys beside each field read, mirroring the
// success responses above.
func writeOIDCRestJSONError(w http.ResponseWriter, status int, code, message string) {
	if status == 0 {
		status = http.StatusBadRequest
	}
	shape := ssooidctypes.ExpiredTokenException{ // canonical member set for ALL ssooidc exceptions
		Error_:            aws.String(oauthErrorCode(code)),
		Error_description: aws.String(message),
		Message:           aws.String(message),
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Amzn-ErrorType", code)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":             aws.ToString(shape.Error_),
		"error_description": aws.ToString(shape.Error_description),
		"message":           aws.ToString(shape.Message),
	})
}

// oauthErrorCode derives the RFC 6749 error token from a smithy exception
// name: ExpiredTokenException → expired_token, InvalidGrantException →
// invalid_grant — the same correspondence the real sso-oidc service uses.
func oauthErrorCode(code string) string {
	base := strings.TrimSuffix(code, "Exception")
	var b strings.Builder
	for i, r := range base {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func writeRestJSONError(w http.ResponseWriter, status int, code, message string) {
	if status == 0 {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Amzn-ErrorType", code)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}
