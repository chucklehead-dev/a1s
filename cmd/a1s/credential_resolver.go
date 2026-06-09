package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	ststypes "github.com/aws/aws-sdk-go-v2/service/sts/types"

	"github.com/chucklehead-dev/a1s/internal/config"
)

type credentialChallengeKind string

const (
	credentialChallengeMFA        credentialChallengeKind = "mfa"
	credentialChallengeExpiredSSO credentialChallengeKind = "expired_sso"
	credentialChallengeRefresh    credentialChallengeKind = "refresh"
)

type credentialChallengeError struct {
	CredentialID                config.CredentialID
	SSORegistrationCredentialID config.CredentialID
	Kind                        credentialChallengeKind
	Err                         error
}

func (e credentialChallengeError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("credential challenge %s for %s: %v", e.Kind, e.CredentialID, e.Err)
	}
	return fmt.Sprintf("credential challenge %s for %s", e.Kind, e.CredentialID)
}

func (e credentialChallengeError) Unwrap() error {
	return e.Err
}

func isCredentialChallenge(err error) (credentialChallengeError, bool) {
	var challenge credentialChallengeError
	if errors.As(err, &challenge) {
		return challenge, true
	}
	return credentialChallengeError{}, false
}

type contextCredentialResolver struct {
	index            config.ScopeIndex
	creds            config.Creds
	ssoClients       map[config.CredentialID]*ssoClient
	resolved         map[config.CredentialID]credentialResolution
	mfaTokenCodes    map[config.CredentialID]string
	sdkConfigLoader  func(context.Context, string) (aws.Config, error)
	stsClientFactory func(aws.Config) stsAPI
}

type stsAPI interface {
	stscreds.AssumeRoleAPIClient
	GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error)
}

func newContextCredentialResolver(index config.ScopeIndex, creds config.Creds) *contextCredentialResolver {
	return &contextCredentialResolver{
		index:         index,
		creds:         creds,
		ssoClients:    map[config.CredentialID]*ssoClient{},
		resolved:      map[config.CredentialID]credentialResolution{},
		mfaTokenCodes: map[config.CredentialID]string{},
		sdkConfigLoader: func(ctx context.Context, profile string) (aws.Config, error) {
			var opts []func(*awsconfig.LoadOptions) error
			if profile != "" {
				opts = append(opts, awsconfig.WithSharedConfigProfile(profile))
			}
			return awsconfig.LoadDefaultConfig(ctx, opts...)
		},
		stsClientFactory: func(cfg aws.Config) stsAPI {
			return sts.NewFromConfig(cfg)
		},
	}
}

func (r *contextCredentialResolver) syncCreds(creds config.Creds) {
	r.creds = creds
	r.ssoClients = map[config.CredentialID]*ssoClient{}
	r.resolved = map[config.CredentialID]credentialResolution{}
}

func (r *contextCredentialResolver) submitCredentialChallenge(challenge credentialChallengeError, response string) error {
	switch challenge.Kind {
	case credentialChallengeMFA:
		tokenCode := strings.TrimSpace(response)
		if tokenCode == "" {
			return fmt.Errorf("MFA token code is required")
		}
		r.mfaTokenCodes[challenge.CredentialID] = tokenCode
		delete(r.resolved, challenge.CredentialID)
		return nil
	case credentialChallengeExpiredSSO, credentialChallengeRefresh:
		delete(r.resolved, challenge.CredentialID)
		return nil
	default:
		return fmt.Errorf("credential challenge %q is not supported", challenge.Kind)
	}
}

func (r *contextCredentialResolver) ResolveCredential(ctx context.Context, id config.CredentialID) (credentialResolution, error) {
	return r.resolveCredential(ctx, id, map[config.CredentialID]bool{})
}

func (r *contextCredentialResolver) resolveCredential(ctx context.Context, id config.CredentialID, stack map[config.CredentialID]bool) (credentialResolution, error) {
	if got, ok := r.resolved[id]; ok {
		return got, nil
	}
	if stack[id] {
		return credentialResolution{}, fmt.Errorf("credential %q source chain contains a cycle", id)
	}
	stack[id] = true
	defer delete(stack, id)

	cc, ok := r.index.Credentials[id]
	if !ok {
		return credentialResolution{}, fmt.Errorf("credential %q does not exist", id)
	}
	var (
		out credentialResolution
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
		return credentialResolution{}, err
	}
	r.resolved[id] = out
	return out, nil
}

func (r *contextCredentialResolver) resolveSDK(ctx context.Context, id config.CredentialID, cc config.Credential) (credentialResolution, error) {
	profile := ""
	if cc.SDKProfile != nil {
		profile = cc.SDKProfile.Profile
	}
	cfg, err := r.sdkConfigLoader(ctx, profile)
	if err != nil {
		return credentialResolution{}, fmt.Errorf("load SDK credentials for %q: %w", id, err)
	}
	if cfg.Credentials == nil {
		return credentialResolution{}, fmt.Errorf("load SDK credentials for %q: no provider returned", id)
	}
	accountID, err := r.sdkAccountID(ctx, id, cfg)
	if err != nil {
		return credentialResolution{}, err
	}
	return credentialResolution{
		Provider: cfg.Credentials,
		Identity: credentialIdentity{
			CredentialID: id,
			Provider:     config.CredentialProviderSDKProfile,
			AccountID:    accountID,
		},
		Config: cfg,
	}, nil
}

func (r *contextCredentialResolver) sdkAccountID(ctx context.Context, id config.CredentialID, cfg aws.Config) (string, error) {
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

func (r *contextCredentialResolver) resolveSSORole(id config.CredentialID, cc config.Credential) (credentialResolution, error) {
	if cc.SSORole == nil {
		return credentialResolution{}, fmt.Errorf("credential %q missing ssoRole provider details", id)
	}
	registrationID := cc.SSORole.RegistrationCredentialID
	registration, ok := r.index.Credentials[registrationID]
	if !ok {
		return credentialResolution{}, fmt.Errorf("SSO registration credential %q does not exist", registrationID)
	}
	if registration.Provider != config.CredentialProviderSSORegistration || registration.SSORegistration == nil {
		return credentialResolution{}, fmt.Errorf("credential %q is not an SSO registration", registrationID)
	}
	ssoCreds := r.creds.SSORegistrations[registrationID]
	if ssoNeedsAuthorization(ssoCreds) {
		return credentialResolution{}, credentialChallengeError{
			CredentialID:                id,
			SSORegistrationCredentialID: registrationID,
			Kind:                        credentialChallengeExpiredSSO,
			Err:                         fmt.Errorf("SSO registration %q is not authorized", registrationID),
		}
	}
	client := r.ssoClient(registrationID, *registration.SSORegistration)
	cfg := aws.Config{
		Region:      registration.SSORegistration.Region,
		Credentials: client.roleCredentialsProvider(cc.SSORole.AccountID, cc.SSORole.RoleName),
	}
	return credentialResolution{
		Provider: cfg.Credentials,
		Identity: credentialIdentity{
			CredentialID: id,
			Provider:     config.CredentialProviderSSORole,
			AccountID:    cc.SSORole.AccountID,
			AccountName:  cc.SSORole.AccountName,
			RoleName:     cc.SSORole.RoleName,
		},
		Config: cfg,
	}, nil
}

func (r *contextCredentialResolver) resolveAssumeRole(ctx context.Context, id config.CredentialID, cc config.Credential, stack map[config.CredentialID]bool) (credentialResolution, error) {
	if cc.AssumeRole == nil {
		return credentialResolution{}, fmt.Errorf("credential %q missing assumeRole provider details", id)
	}
	opts := cc.AssumeRole
	var mfaToken string
	if opts.SerialNumber != "" {
		mfaToken = strings.TrimSpace(r.mfaTokenCodes[id])
		if mfaToken == "" {
			return credentialResolution{}, credentialChallengeError{
				CredentialID: id,
				Kind:         credentialChallengeMFA,
				Err:          fmt.Errorf("MFA token required for assume role %q", opts.RoleARN),
			}
		}
		delete(r.mfaTokenCodes, id)
	}
	source, err := r.resolveCredential(ctx, opts.SourceCredentialID, stack)
	if err != nil {
		return credentialResolution{}, fmt.Errorf("resolve source credentials for %q: %w", id, err)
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
	return credentialResolution{
		Provider: provider,
		Identity: credentialIdentity{
			CredentialID: id,
			Provider:     config.CredentialProviderAssumeRole,
			AccountID:    accountIDFromRoleARN(opts.RoleARN),
			RoleName:     opts.RoleARN,
		},
		Config: cfg,
	}, nil
}

func ssoNeedsAuthorization(creds config.SSOCreds) bool {
	if creds.AccessToken == "" || creds.RefreshToken == "" {
		return true
	}
	return !creds.TokenValid() && !creds.ClientRegistrationValid()
}

func (r *contextCredentialResolver) ssoClient(id config.CredentialID, reg config.SSORegistrationCredentialProvider) *ssoClient {
	if got, ok := r.ssoClients[id]; ok {
		return got
	}
	client := newSSORegistrationClient(reg, r.creds.SSORegistrations[id])
	r.ssoClients[id] = client
	return client
}
