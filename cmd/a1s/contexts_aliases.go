package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
)

// TRANSITIONAL aliases for the contexts carve: the auth infrastructure
// (ssoClient, resolver, runtime), the SSO/scope commands, and their messages
// live in internal/app/contexts; these keep the package-local names while the
// UI cluster migrates. Deleted in the carve's final slice.
type ssoClient = contexts.SSOClient

type deviceAuthParams = contexts.DeviceAuthParams

type credentialChallengeKind = contexts.ChallengeKind

const (
	credentialChallengeMFA        = contexts.ChallengeMFA
	credentialChallengeExpiredSSO = contexts.ChallengeExpiredSSO
	credentialChallengeRefresh    = contexts.ChallengeRefresh
)

type credentialChallengeError = contexts.ChallengeError

type contextCredentialResolver = contexts.CredentialResolver

type credentialResolution = contexts.CredentialResolution

type credentialIdentity = contexts.CredentialIdentity

type credentialResolver = contexts.Resolver

type contextRuntime = contexts.Runtime

type resourceContextRuntime = contexts.RegionRuntime

type accountRoleItem = contexts.AccountRoleItem

type regionItem = contexts.RegionItem

type deviceAuthStartedMsg = contexts.DeviceAuthStartedMsg

type ssoRegistrationRegisteredMsg = contexts.SSORegistrationRegisteredMsg

type authPollMsg = contexts.AuthPollMsg

type authCompleteMsg = contexts.AuthCompleteMsg

type authTimeoutMsg = contexts.AuthTimeoutMsg

type ssoAccountRolesLoadedMsg = contexts.SSOAccountRolesLoadedMsg

type ssoAccountRolesStreamMsg = contexts.SSOAccountRolesStreamMsg

type ssoAccountRolesStreamEvent = contexts.SSOAccountRolesStreamEvent

type ssoAccountRolesLoadErrMsg = contexts.SSOAccountRolesLoadErrMsg

type credentialRegionsLoadedMsg = contexts.CredentialRegionsLoadedMsg

type credentialRegionsLoadErrMsg = contexts.CredentialRegionsLoadErrMsg

var (
	defaultRegions                 = contexts.DefaultRegions
	newSSORegistrationClient       = contexts.NewSSORegistrationClient
	newSSOClientFromCreds          = contexts.NewSSOClientFromCreds
	newContextCredentialResolver   = contexts.NewCredentialResolver
	newContextRuntime              = contexts.NewRuntime
	isCredentialChallenge          = contexts.IsChallenge
	ssoNeedsAuthorization          = contexts.SSONeedsAuthorization
	registerSSOClientCmd           = contexts.RegisterSSOClientCmd
	startDeviceAuthorizationCmd    = contexts.StartDeviceAuthorizationCmd
	registerAndStartDeviceAuthCmd  = contexts.RegisterAndStartDeviceAuthCmd
	authorizeSSOClientCmd          = contexts.AuthorizeSSOClientCmd
	loadSsoAccountRolesCmd         = contexts.LoadSsoAccountRolesCmd
	streamSsoAccountRolesCmd       = contexts.StreamSsoAccountRolesCmd
	waitForSsoAccountRolesStream   = contexts.WaitForSsoAccountRolesStream
	loadCredentialRegionsCmd       = contexts.LoadCredentialRegionsCmd
	deviceDeadline                 = contexts.DeviceDeadline
	accountRoleItems               = contexts.AccountRoleItems
	accountRolesFromItems          = contexts.AccountRolesFromItems
	accountRoleItemsFromCache      = contexts.AccountRoleItemsFromCache
	regionItems                    = contexts.RegionItems
	regionsFromItems               = contexts.RegionsFromItems
	regionItemsFromCache           = contexts.RegionItemsFromCache
	accountIDFromRoleARN           = contexts.AccountIDFromRoleARN
	newGroupScopeID                = contexts.NewGroupScopeID
	credentialAliasExists          = contexts.CredentialAliasExists
	credentialAliasConflict        = contexts.CredentialAliasConflict
	usedCredentialAliases          = contexts.UsedCredentialAliases
	defaultSSORoleCredentialAlias  = contexts.DefaultSSORoleCredentialAlias
	uniqueCredentialAlias          = contexts.UniqueCredentialAlias
	existingSSORoleCredentialAlias = contexts.ExistingSSORoleCredentialAlias
	newCredentialID                = contexts.NewCredentialID
	targetAliasFromConfig          = contexts.TargetAliasFromConfig
	targetAliasConflict            = contexts.TargetAliasConflict
	renameTargetAlias              = contexts.RenameTargetAlias
	resolveCredential              = contexts.ResolveCredentialToken
	ssoRegistrationFingerprint     = contexts.SSORegistrationFingerprint
	credentialContextFingerprint   = contexts.CredentialContextFingerprint
	parseOptionalInt32             = contexts.ParseOptionalInt32
	parseCredentialTags            = contexts.ParseCredentialTags
	defaultRegionScopeAliases      = contexts.DefaultRegionScopeAliases
	defaultGroupAlias              = contexts.DefaultGroupAlias
	firstTargetAliasConflict       = contexts.FirstTargetAliasConflict
	newRegionScopeID               = contexts.NewRegionScopeID
)

var (
	splitCSV       = contexts.SplitCSV
	containsString = contexts.ContainsString
	nonEmpty       = contexts.NonEmpty
)

type contextTableKind = contexts.TableKind

const (
	contextTableCredentials = contexts.TableCredentials
	contextTableSSO         = contexts.TableSSO
	contextTableResources   = contexts.TableResources
	contextTableAliases     = contexts.TableAliases
)

type contextTableMode = contexts.TableMode

const (
	contextTableModeTable                    = contexts.TableModeTable
	contextTableModeGroupPrompt              = contexts.TableModeGroupPrompt
	contextTableModeSDKPrompt                = contexts.TableModeSDKPrompt
	contextTableModeAssumeRolePrompt         = contexts.TableModeAssumeRolePrompt
	contextTableModeSSOPrompt                = contexts.TableModeSSOPrompt
	contextTableModeA1SSSOAccountRoles       = contexts.TableModeA1SSSOAccountRoles
	contextTableModeA1SSOAliasPrompt         = contexts.TableModeA1SSOAliasPrompt
	contextTableModeSSORegistrationModal     = contexts.TableModeSSORegistrationModal
	contextTableModeRenamePrompt             = contexts.TableModeRenamePrompt
	contextTableModeResourceCredentialSelect = contexts.TableModeResourceCredentialSelect
	contextTableModeResourceRegionPicker     = contexts.TableModeResourceRegionPicker
	contextTableModeDeletePrompt             = contexts.TableModeDeletePrompt
	contextTableModeEnd                      = contexts.TableModeEnd
)

const (
	contextGroupAliasField  = contexts.GroupAliasField
	contextSDKAliasField    = contexts.SDKAliasField
	contextSDKProfileField  = contexts.SDKProfileField
	contextSSOAliasField    = contexts.SSOAliasField
	contextSSOStartURLField = contexts.SSOStartURLField
	contextSSORegionField   = contexts.SSORegionField
	contextRenameAliasField = contexts.RenameAliasField
)

type contextDeletePlan = contexts.DeletePlan

const (
	contextAssumeRoleAliasField             = contexts.AssumeRoleAliasField
	contextAssumeRoleSourceField            = contexts.AssumeRoleSourceField
	contextAssumeRoleRoleARNField           = contexts.AssumeRoleRoleARNField
	contextAssumeRoleSessionNameField       = contexts.AssumeRoleSessionNameField
	contextAssumeRoleDurationSecondsField   = contexts.AssumeRoleDurationSecondsField
	contextAssumeRoleExternalIDField        = contexts.AssumeRoleExternalIDField
	contextAssumeRoleMFASerialField         = contexts.AssumeRoleMFASerialField
	contextAssumeRoleSourceIdentityField    = contexts.AssumeRoleSourceIdentityField
	contextAssumeRoleTagsField              = contexts.AssumeRoleTagsField
	contextAssumeRoleTransitiveTagKeysField = contexts.AssumeRoleTransitiveTagKeysField
	contextAssumeRolePolicyField            = contexts.AssumeRolePolicyField
)

var CredentialContextByID = contexts.CredentialContextByID

type credentialChallengeRetryKind = contexts.ChallengeRetryKind

const (
	credentialRetryNone                           = contexts.RetryNone
	credentialRetryActivateTarget                 = contexts.RetryActivateTarget
	credentialRetryActivateTargetForTypeSelection = contexts.RetryActivateTargetForTypeSelection
	credentialRetryResourceRegions                = contexts.RetryResourceRegions
)

type credentialChallengeRetry = contexts.ChallengeRetry

type credentialPromptScreen = contexts.CredentialPromptScreen

type credentialEncryptionScreen = contexts.EncryptionScreen
