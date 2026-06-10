package contexts

import (
	"github.com/aws/aws-sdk-go-v2/service/account"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

// Loaders is the construction-stable provider seam: how the cluster builds
// the SSO account/role lister and the per-credential region lister. Tests
// inject fakes; production uses the defaults.
type Loaders struct {
	Accounts func(c *SSOClient) awsclient.AccountLister
	Regions  func(r CredentialResolution) awsclient.RegionLister
}

// Session carries the cluster's construction-stable dependencies. Keys and
// Styles are immutable construction values shared by every cluster Session;
// the single-source rule binds the mutable deps (ScopeCache pointer — the
// model owns its lifecycle).
type Session struct {
	Keys            keys.Map
	Styles          theme.Styles
	ScopeCache      *scopecache.Cache
	ReservedAliases []string
	Loaders         Loaders
}

// Component is the contexts cluster: scope-index/credential state plus (as
// the carve proceeds) the table, prompt, and modal screens. It is the SINGLE
// source for Index/Issues/Runtime/Creds — the model holds no duplicates.
type Component struct {
	Session Session

	Table TableScreen

	// TRANSITIONAL hooks to the auth family (credential prompt, encryption,
	// SSO registration modal), which moves in the next slice; cmd/a1s installs
	// them at construction and the final slice deletes them.
	OpenSSORegistrationModalHook func(h Host, id config.CredentialID) tea.Cmd
	PersistSsoCredsHook          func(h Host, id config.CredentialID, creds config.SSOCreds)
	RegisterAndAuthorizeHook     func(h Host) tea.Cmd
	// OpenRegionLoadChallengeHook opens the credential challenge prompt for a
	// failed region listing, with a retry that reopens the region picker.
	// Reports whether the error was a challenge (and the prompt opened).
	OpenRegionLoadChallengeHook func(h Host, err error, credentialID config.CredentialID) bool

	Index  config.ScopeIndex
	Issues []string
	// Runtime is nil while Issues is non-empty.
	Runtime *Runtime
	Creds   config.Creds
}

// Options are the construction inputs for New.
type Options struct {
	Keys            keys.Map
	Styles          theme.Styles
	ScopeCache      *scopecache.Cache
	ReservedAliases []string
	Loaders         Loaders
}

func New(opts Options) Component {
	return Component{
		Table: NewTableScreen(),
		Session: Session{
			Keys:            opts.Keys,
			Styles:          opts.Styles,
			ScopeCache:      opts.ScopeCache,
			ReservedAliases: opts.ReservedAliases,
			Loaders:         opts.Loaders,
		},
	}
}

// Init derives the scope index from config and builds the runtime when the
// index is clean. Index and Issues are recorded even when invalid so the
// table can surface them.
func (c *Component) Init(cfg config.Config, creds config.Creds) {
	c.Creds = creds
	c.Index, c.Issues = cfg.ScopeIndex(c.Session.ReservedAliases)
	if len(c.Issues) == 0 {
		c.Runtime = NewRuntime(c.Index, NewCredentialResolver(c.Index, c.Creds))
	}
}

// RefreshFromConfig re-derives the scope index after a config mutation,
// rebinding the runtime and resolver on success. A non-empty issue list means
// the mutation must be rolled back (ApplyConfigMutation's contract).
func (c *Component) RefreshFromConfig(cfg *config.Config) []string {
	idx, issues := cfg.ScopeIndex(c.Session.ReservedAliases)
	if len(issues) > 0 {
		return issues
	}
	c.Index = idx
	c.Issues = nil
	if c.Runtime != nil {
		c.Runtime.Rebind(idx)
		if resolver, ok := c.Runtime.Resolver().(*CredentialResolver); ok {
			resolver.RebindIndex(idx)
			resolver.SyncCreds(c.Creds)
		}
	} else {
		c.Runtime = NewRuntime(idx, NewCredentialResolver(idx, c.Creds))
	}
	return nil
}

// SyncResolverCreds pushes the Component's credentials into the resolver and
// drops every cached region runtime so the next access re-resolves.
func (c *Component) SyncResolverCreds() {
	if c.Runtime == nil {
		return
	}
	c.Runtime.ResetResolved()
	if resolver, ok := c.Runtime.Resolver().(*CredentialResolver); ok {
		resolver.SyncCreds(c.Creds)
	}
}

func cloneCreds(in config.Creds) config.Creds {
	out := config.Creds{}
	if in.SSORegistrations != nil {
		out.SSORegistrations = make(map[config.CredentialID]config.SSOCreds, len(in.SSORegistrations))
		for id, creds := range in.SSORegistrations {
			out.SSORegistrations[id] = creds
		}
	}
	return out
}

// UpdateCreds mutates the Component's credentials and persists them through
// the host in one step, rolling back on save failure.
func (c *Component) UpdateCreds(h Host, mutate func(*config.Creds)) error {
	old := cloneCreds(c.Creds)
	mutate(&c.Creds)
	if err := h.SaveCreds(c.Creds); err != nil {
		c.Creds = old
		return err
	}
	return nil
}

func (c *Component) openSSORegistrationModalSeam(h Host, id config.CredentialID) tea.Cmd {
	if c.OpenSSORegistrationModalHook == nil {
		return nil
	}
	return c.OpenSSORegistrationModalHook(h, id)
}

func (c *Component) registerAndAuthorizeSeam(h Host) tea.Cmd {
	if c.RegisterAndAuthorizeHook == nil {
		return nil
	}
	return c.RegisterAndAuthorizeHook(h)
}

func (c *Component) persistSsoCredsSeam(h Host, id config.CredentialID, creds config.SSOCreds) {
	if c.PersistSsoCredsHook != nil {
		c.PersistSsoCredsHook(h, id, creds)
	}
}

// accountLister builds the account/role lister for an SSO client through the
// Session's provider seam (tests inject fakes).
func (c *Component) accountLister(client *SSOClient) awsclient.AccountLister {
	if c.Session.Loaders.Accounts != nil {
		return c.Session.Loaders.Accounts(client)
	}
	return client.AccountLister()
}

// regionListerFor builds the per-credential region lister through the
// Session's provider seam.
func (c *Component) regionListerFor(resolved CredentialResolution) awsclient.RegionLister {
	if c.Session.Loaders.Regions != nil {
		return c.Session.Loaders.Regions(resolved)
	}
	cfg := resolved.Config
	cfg.Credentials = resolved.Provider
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	return awsclient.AccountRegionLister{Account: account.NewFromConfig(cfg)}
}
