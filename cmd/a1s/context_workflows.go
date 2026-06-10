package main

import "github.com/chucklehead-dev/a1s/internal/config"

// applyConfigMutation runs mutate against m.cfg optimistically and re-derives
// the scope index/runtime from the result. When validation reports issues the
// pre-mutation config is restored exactly (deep snapshot), so no half-applied
// state survives to be persisted by a later flow — previously every site
// hand-rolled its own rollback (slice truncation, old-value restore) and the
// alias rename had none. The index/runtime need no re-derivation on failure:
// refreshContextRuntimeFromConfig leaves them untouched when validation fails.
// Callers own status wording, persistConfig on success, and any non-config
// state (m.creds) their mutation also touches.
func (m *model) applyConfigMutation(mutate func(cfg *config.Config)) []string {
	snapshot, err := m.cfg.Clone()
	if err != nil {
		return []string{"snapshot config before mutation: " + err.Error()}
	}
	mutate(&m.cfg)
	issues := m.refreshContextRuntimeFromConfig()
	if len(issues) > 0 {
		m.cfg = snapshot
	}
	return issues
}

func (m *model) refreshContextRuntimeFromConfig() []string {
	idx, issues := m.cfg.ScopeIndex(builtinCommandAliases())
	if len(issues) > 0 {
		return issues
	}
	m.contextIndex = idx
	m.contextIssues = nil
	if m.contextRuntime != nil {
		m.contextRuntime.Rebind(idx)
		if resolver, ok := m.contextRuntime.Resolver().(*contextCredentialResolver); ok {
			resolver.RebindIndex(idx)
			resolver.SyncCreds(m.creds)
		}
	} else {
		m.contextRuntime = newContextRuntime(idx, newContextCredentialResolver(idx, m.creds))
	}
	return nil
}
