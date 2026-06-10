package main

import "github.com/chucklehead-dev/a1s/internal/config"

func (m *model) refreshContextRuntimeFromConfig() []string {
	idx, issues := m.cfg.ScopeIndex(builtinCommandAliases())
	if len(issues) > 0 {
		return issues
	}
	m.contextIndex = idx
	m.contextIssues = nil
	if m.contextRuntime != nil {
		m.contextRuntime.index = idx
		m.contextRuntime.resolved = map[config.RegionScopeID]*resourceContextRuntime{}
		if resolver, ok := m.contextRuntime.resolver.(*contextCredentialResolver); ok {
			resolver.index = idx
			resolver.syncCreds(m.creds)
		}
	} else {
		m.contextRuntime = newContextRuntime(idx, newContextCredentialResolver(idx, m.creds))
	}
	return nil
}
