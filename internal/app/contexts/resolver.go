package contexts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	ststypes "github.com/aws/aws-sdk-go-v2/service/sts/types"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
)

type ChallengeKind string

const (
	ChallengeMFA        ChallengeKind = "mfa"
	ChallengeExpiredSSO ChallengeKind = "expired_sso"
	ChallengeRefresh    ChallengeKind = "refresh"
)

type ChallengeError struct {
	CredentialID                config.CredentialID
	SSORegistrationCredentialID config.CredentialID
	Kind                        ChallengeKind
	Err                         error
}

func (e ChallengeError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("credential challenge %s for %s: %v", e.Kind, e.CredentialID, e.Err)
	}
	return fmt.Sprintf("credential challenge %s for %s", e.Kind, e.CredentialID)
}

func (e ChallengeError) Unwrap() error {
	return e.Err
}

func IsChallenge(err error) (ChallengeError, bool) {
	var challenge ChallengeError
	if errors.As(err, &challenge) {
		return challenge, true
	}
	return ChallengeError{}, false
}

type CredentialResolver struct {
	mu               sync.Mutex
	index            config.ScopeIndex
	creds            config.Creds
	ssoClients       map[config.CredentialID]*SSOClient
	resolved         map[config.CredentialID]CredentialResolution
	mfaTokenCodes    map[config.CredentialID]string
	sdkConfigLoader  func(context.Context, string) (aws.Config, error)
	stsClientFactory func(aws.Config) STSAPI
}

// STSAPI is the STS seam the resolver uses for assume-role and caller
// identity; exported so whole-model tests can stub it.
type STSAPI interface {
	stscreds.AssumeRoleAPIClient
	GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error)
}

func NewCredentialResolver(index config.ScopeIndex, creds config.Creds) *CredentialResolver {
	return &CredentialResolver{
		index:         index,
		creds:         creds,
		ssoClients:    map[config.CredentialID]*SSOClient{},
		resolved:      map[config.CredentialID]CredentialResolution{},
		mfaTokenCodes: map[config.CredentialID]string{},
		sdkConfigLoader: func(ctx context.Context, profile string) (aws.Config, error) {
			var opts []func(*awsconfig.LoadOptions) error
			if profile != "" {
				opts = append(opts, awsconfig.WithSharedConfigProfile(profile))
			}
			return awsconfig.LoadDefaultConfig(ctx, opts...)
		},
		stsClientFactory: func(cfg aws.Config) STSAPI {
			return sts.NewFromConfig(cfg, func(o *sts.Options) {
				awsclient.ApplyBaseEndpoint(&o.BaseEndpoint, "STS")
			})
		},
	}
}

// SetSDKConfigLoader overrides how SDK shared-config profiles load (tests).
func (r *CredentialResolver) SetSDKConfigLoader(f func(context.Context, string) (aws.Config, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sdkConfigLoader = f
}

// SetSTSClientFactory overrides STS client construction (tests).
func (r *CredentialResolver) SetSTSClientFactory(f func(aws.Config) STSAPI) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stsClientFactory = f
}

// RebindIndex swaps the scope index after a config change.
func (r *CredentialResolver) RebindIndex(index config.ScopeIndex) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.index = index
}

func (r *CredentialResolver) SyncCreds(creds config.Creds) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.creds = creds
	r.ssoClients = map[config.CredentialID]*SSOClient{}
	r.resolved = map[config.CredentialID]CredentialResolution{}
}

func (r *CredentialResolver) SubmitChallenge(challenge ChallengeError, response string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch challenge.Kind {
	case ChallengeMFA:
		tokenCode := strings.TrimSpace(response)
		if tokenCode == "" {
			return fmt.Errorf("MFA token code is required")
		}
		r.mfaTokenCodes[challenge.CredentialID] = tokenCode
		delete(r.resolved, challenge.CredentialID)
		return nil
	case ChallengeExpiredSSO, ChallengeRefresh:
		delete(r.resolved, challenge.CredentialID)
		return nil
	default:
		return fmt.Errorf("credential challenge %q is not supported", challenge.Kind)
	}
}

func (r *CredentialResolver) ResolveCredential(ctx context.Context, id config.CredentialID) (CredentialResolution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resolveCredential(ctx, id, map[config.CredentialID]bool{})
}

func (r *CredentialResolver) resolveCredential(ctx context.Context, id config.CredentialID, stack map[config.CredentialID]bool) (CredentialResolution, error) {
	if got, ok := r.resolved[id]; ok {
		return got, nil
	}
	if stack[id] {
		return CredentialResolution{}, fmt.Errorf("credential %q source chain contains a cycle", id)
	}
	stack[id] = true
	defer delete(stack, id)

	cc, ok := r.index.Credentials[id]
	if !ok {
		return CredentialResolution{}, fmt.Errorf("credential %q does not exist", id)
	}
	var (
		out CredentialResolution
		err error
	)
	switch cc.Provider {
	case config.CredentialProviderSSORegistration:
		err = fmt.Errorf("credential provider %q for %q does not resolve AWS credentials", cc.Provider, id)
	case config.CredentialProviderSSORole:
		out, err = r.resolveSSORole(id, cc)
	case config.CredentialProviderSDKProfile:
		out, err = r.resolveSDK(ctx, id, cc)
	case config.CredentialProviderAssumeRole:
		out, err = r.resolveAssumeRole(ctx, id, cc, stack)
	default:
		err = fmt.Errorf("credential provider %q for %q is not supported", cc.Provider, id)
	}
	if err != nil {
		return CredentialResolution{}, err
	}
	r.resolved[id] = out
	return out, nil
}

func (r *CredentialResolver) resolveSDK(ctx context.Context, id config.CredentialID, cc config.Credential) (CredentialResolution, error) {
	profile := ""
	if cc.SDKProfile != nil {
		profile = cc.SDKProfile.Profile
	}
	cfg, err := r.sdkConfigLoader(ctx, profile)
	if err != nil {
		return CredentialResolution{}, fmt.Errorf("load SDK credentials for %q: %w", id, err)
	}
	if cfg.Credentials == nil {
		return CredentialResolution{}, fmt.Errorf("load SDK credentials for %q: no provider returned", id)
	}
	accountID, err := r.sdkAccountID(ctx, id, cfg)
	if err != nil {
		return CredentialResolution{}, err
	}
	return CredentialResolution{
		Provider: cfg.Credentials,
		Identity: CredentialIdentity{
			CredentialID: id,
			Provider:     config.CredentialProviderSDKProfile,
			AccountID:    accountID,
		},
		Config: cfg,
	}, nil
}

func (r *CredentialResolver) sdkAccountID(ctx context.Context, id config.CredentialID, cfg aws.Config) (string, error) {
	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return "", fmt.Errorf("resolve SDK account for %q: retrieve credentials: %w", id, err)
	}
	if accountID := strings.TrimSpace(creds.AccountID); accountID != "" {
		return accountID, nil
	}
	stsCfg := cfg
	if stsCfg.Region == "" {
		stsCfg.Region = "us-east-1"
	}
	client := r.stsClientFactory(stsCfg)
	if client == nil {
		return "", fmt.Errorf("resolve SDK account for %q: STS client is not configured", id)
	}
	out, err := client.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", fmt.Errorf("resolve SDK account for %q: get caller identity: %w", id, err)
	}
	if out == nil {
		return "", fmt.Errorf("resolve SDK account for %q: get caller identity returned no account", id)
	}
	accountID := strings.TrimSpace(aws.ToString(out.Account))
	if accountID == "" {
		return "", fmt.Errorf("resolve SDK account for %q: get caller identity returned no account", id)
	}
	return accountID, nil
}

func (r *CredentialResolver) resolveSSORole(id config.CredentialID, cc config.Credential) (CredentialResolution, error) {
	if cc.SSORole == nil {
		return CredentialResolution{}, fmt.Errorf("credential %q missing ssoRole provider details", id)
	}
	registrationID := cc.SSORole.RegistrationCredentialID
	registration, ok := r.index.Credentials[registrationID]
	if !ok {
		return CredentialResolution{}, fmt.Errorf("SSO registration credential %q does not exist", registrationID)
	}
	if registration.Provider != config.CredentialProviderSSORegistration || registration.SSORegistration == nil {
		return CredentialResolution{}, fmt.Errorf("credential %q is not an SSO registration", registrationID)
	}
	ssoCreds := r.creds.SSORegistrations[registrationID]
	if SSONeedsAuthorization(ssoCreds) {
		return CredentialResolution{}, ChallengeError{
			CredentialID:                id,
			SSORegistrationCredentialID: registrationID,
			Kind:                        ChallengeExpiredSSO,
			Err:                         fmt.Errorf("SSO registration %q is not authorized", registrationID),
		}
	}
	client := r.ssoClientLocked(registrationID, *registration.SSORegistration)
	cfg := aws.Config{
		Region:      registration.SSORegistration.Region,
		Credentials: client.RoleCredentialsProvider(cc.SSORole.AccountID, cc.SSORole.RoleName),
	}
	return CredentialResolution{
		Provider: cfg.Credentials,
		Identity: CredentialIdentity{
			CredentialID: id,
			Provider:     config.CredentialProviderSSORole,
			AccountID:    cc.SSORole.AccountID,
			AccountName:  cc.SSORole.AccountName,
			RoleName:     cc.SSORole.RoleName,
		},
		Config: cfg,
	}, nil
}

func (r *CredentialResolver) resolveAssumeRole(ctx context.Context, id config.CredentialID, cc config.Credential, stack map[config.CredentialID]bool) (CredentialResolution, error) {
	if cc.AssumeRole == nil {
		return CredentialResolution{}, fmt.Errorf("credential %q missing assumeRole provider details", id)
	}
	opts := cc.AssumeRole
	var mfaToken string
	if opts.SerialNumber != "" {
		mfaToken = strings.TrimSpace(r.mfaTokenCodes[id])
		if mfaToken == "" {
			return CredentialResolution{}, ChallengeError{
				CredentialID: id,
				Kind:         ChallengeMFA,
				Err:          fmt.Errorf("MFA token required for assume role %q", opts.RoleARN),
			}
		}
		delete(r.mfaTokenCodes, id)
	}
	source, err := r.resolveCredential(ctx, opts.SourceCredentialID, stack)
	if err != nil {
		return CredentialResolution{}, fmt.Errorf("resolve source credentials for %q: %w", id, err)
	}
	cfg := source.Config
	cfg.Credentials = source.Provider
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	client := r.stsClientFactory(cfg)
	provider := aws.NewCredentialsCache(stscreds.NewAssumeRoleProvider(client, opts.RoleARN, func(o *stscreds.AssumeRoleOptions) {
		if opts.SessionName != "" {
			o.RoleSessionName = opts.SessionName
		}
		if opts.DurationSeconds > 0 {
			o.Duration = time.Duration(opts.DurationSeconds) * time.Second
		}
		if opts.ExternalID != "" {
			o.ExternalID = aws.String(opts.ExternalID)
		}
		if opts.Policy != "" {
			o.Policy = aws.String(opts.Policy)
		}
		if opts.SourceIdentity != "" {
			o.SourceIdentity = aws.String(opts.SourceIdentity)
		}
		if opts.SerialNumber != "" {
			tokenCode := mfaToken
			o.SerialNumber = aws.String(opts.SerialNumber)
			o.TokenProvider = func() (string, error) {
				return tokenCode, nil
			}
		}
		for _, tag := range opts.Tags {
			o.Tags = append(o.Tags, ststypes.Tag{
				Key:   aws.String(tag.Key),
				Value: aws.String(tag.Value),
			})
		}
		o.TransitiveTagKeys = append(o.TransitiveTagKeys, opts.TransitiveTagKeys...)
	}))
	cfg.Credentials = provider
	return CredentialResolution{
		Provider: provider,
		Identity: CredentialIdentity{
			CredentialID: id,
			Provider:     config.CredentialProviderAssumeRole,
			AccountID:    AccountIDFromRoleARN(opts.RoleARN),
			RoleName:     opts.RoleARN,
		},
		Config: cfg,
	}, nil
}

func SSONeedsAuthorization(creds config.SSOCreds) bool {
	if creds.AccessToken == "" || creds.RefreshToken == "" {
		return true
	}
	return !creds.TokenValid() && !creds.ClientRegistrationValid()
}

func (r *CredentialResolver) SSOClient(id config.CredentialID, reg config.SSORegistrationCredentialProvider) *SSOClient {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ssoClientLocked(id, reg)
}

func (r *CredentialResolver) ssoClientLocked(id config.CredentialID, reg config.SSORegistrationCredentialProvider) *SSOClient {
	if got, ok := r.ssoClients[id]; ok {
		return got
	}
	client := NewSSORegistrationClient(reg, r.creds.SSORegistrations[id])
	r.ssoClients[id] = client
	return client
}

// RefreshedSSOCreds returns the token snapshot for each cached SSO client
// whose material has drifted from creds: a lazy refresh_token grant inside
// RoleCredentialsProvider ran on an SDK goroutine, where nothing can reach
// the credential store. Component.PersistRefreshedSSOTokens sweeps these to
// disk from the Update goroutine; without that a rotated refresh token would
// survive only in memory and a restart would resume from the stale one.
func (r *CredentialResolver) RefreshedSSOCreds(creds config.Creds) map[config.CredentialID]config.SSOCreds {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out map[config.CredentialID]config.SSOCreds
	for id, client := range r.ssoClients {
		// A registration deleted from the config must never be resurrected
		// from a lingering client (config mutations reset the client cache,
		// so this is belt-and-braces).
		if _, ok := r.index.Credentials[id]; !ok {
			continue
		}
		snapshot := client.CredsSnapshot()
		if snapshot.AccessToken == "" {
			continue
		}
		have := creds.SSORegistrations[id]
		if snapshot.AccessToken == have.AccessToken &&
			snapshot.RefreshToken == have.RefreshToken &&
			snapshot.TokenExpires.Equal(have.TokenExpires) {
			continue
		}
		if out == nil {
			out = map[config.CredentialID]config.SSOCreds{}
		}
		out[id] = snapshot
	}
	return out
}

// AccountIDFromRoleARN extracts the 12-digit account from a role ARN, or ""
// when the ARN doesn't carry one.
func AccountIDFromRoleARN(arn string) string {
	parts := strings.Split(arn, ":")
	if len(parts) > 4 {
		return parts[4]
	}
	return ""
}
