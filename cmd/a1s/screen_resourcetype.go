package main

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

// resourceTypeScreen is the command/resource prompt over built-ins, resource
// types, resource-type aliases, and target aliases. The visible surface is a
// single-line prompt with inline completion and no dropdown. Matching state is
// a plain item slice, not a hidden list component.
type resourceTypeScreen struct {
	items  []list.Item
	prompt tuiprompt.Model
}

func newResourceTypeScreen() resourceTypeScreen {
	return resourceTypeScreen{prompt: tuiprompt.New()}
}

func (s *resourceTypeScreen) setSize(w, h int) {
	s.prompt.SetWidth(w)
}

func (s *resourceTypeScreen) showCommands(m *model) tea.Cmd {
	var resourceTypes []list.Item
	if m.scopeStore != nil {
		if names, ok := m.scopeStore.GetGlobalTypes(); ok {
			resourceTypes = typeItemsFromNames(names)
		}
	}
	s.setItems(commandPaletteItems(resourceTypeItemsWithAliases(resourceTypes, m.contextIndex.ResourceTypeAliases)))
	s.prompt.SetValue("")
	s.refreshPromptCompletions(m)
	return nil
}

// enter populates the candidate item set from the session cache if available,
// else fires a fetch. The visible prompt starts empty and focused.
func (s *resourceTypeScreen) enter(m *model) tea.Cmd {
	if m.aws == nil || m.browseScope().empty() {
		return s.showCommands(m)
	}
	key := m.browseScopeKey()
	if cached, ok := m.typeCache[key]; ok {
		s.setItems(commandPaletteItems(resourceTypeItemsWithAliases(cached, m.contextIndex.ResourceTypeAliases)))
		s.prompt.SetValue("")
		s.refreshPromptCompletions(m)
		return nil
	}
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, loadResourceTypesCmd(m.typeLister(), m.scopeStore, m.aws.accountID, m.aws.region, m.browseScopeKey()))
}

func (s *resourceTypeScreen) update(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case resourceTypesLoadedMsg:
		// Cache under the result's own scope (harmless), but drop a result that
		// belongs to a different scope than the picker is now open on — e.g. the
		// user opened the palette in account A (slow fetch), closed it, switched
		// to B, and reopened before A's fetch returned. The type fetch carries no
		// generation, so without this scope guard A's types would paint into B's
		// picker and clear the spinner. Mirrors the schemaLoadedMsg guard.
		m.typeCache[msg.scopeKey] = msg.items
		if msg.scopeKey != m.browseScopeKey() {
			return nil
		}
		m.spinnerActive = false
		s.setItems(commandPaletteItems(resourceTypeItemsWithAliases(msg.items, m.contextIndex.ResourceTypeAliases)))
		s.refreshPromptCompletions(m)
		return nil

	case tea.KeyPressMsg:
		event, cmd := s.prompt.Update(msg)
		if event.Kind != tuiprompt.EventNone {
			switch event.Kind {
			case tuiprompt.EventSubmit:
				if text := s.commandText(); text != "" {
					if cmd, handled := s.confirmCommandText(m, text); handled {
						return cmd
					}
				}
				if cmd, handled := s.confirmSelected(m); handled {
					return cmd
				}
				return nil
			case tuiprompt.EventCancel:
				return m.goBack()
			case tuiprompt.EventAcceptCompletion:
				s.refreshPromptCompletions(m)
				return nil
			case tuiprompt.EventCycleCompletion:
				s.refreshPromptCompletions(m)
				return nil
			}
		}
		s.refreshPromptCompletions(m)
		if cmd != nil {
			return cmd
		}
	}

	return nil
}

func (s *resourceTypeScreen) confirmSelected(m *model) (tea.Cmd, bool) {
	switch it := s.selectedItem().(type) {
	case commandPaletteItem:
		return s.runBuiltInCommand(m, it.command), true
	case resourceTypeItem:
		return s.confirm(m, it), true
	default:
		return nil, false
	}
}

// confirm applies the selected type and enters the resource list.
func (s *resourceTypeScreen) confirm(m *model, it resourceTypeItem) tea.Cmd {
	if !m.activeTarget.Complete() && m.activeRegionScope == nil && m.activeGroupScopeID == "" {
		m.status = "⚠ select a region or group scope before browsing a resource type"
		return nil
	}
	m.applyType(it.typeName)
	return m.startResourceList()
}

func (s *resourceTypeScreen) commandText() string {
	return strings.TrimSpace(s.prompt.Value())
}

func (s *resourceTypeScreen) confirmCommandText(m *model, text string) (tea.Cmd, bool) {
	intent := s.resolveCommandText(m, text)
	switch intent.kind {
	case commandPaletteNoIntent:
		return nil, false
	case commandPaletteErrorIntent:
		m.status = intent.status
		return nil, true
	case commandPaletteBuiltInIntent:
		return s.runBuiltInCommand(m, intent.command), true
	case commandPaletteCreateAliasIntent:
		return s.createResourceTypeAlias(m, intent.alias, intent.typeName), true
	case commandPaletteTargetIntent:
		cmd, ok := m.activateTarget(intent.target, intent.typeName, true)
		if !ok {
			if m.status == "" && !m.credentialPromptOpen() {
				m.status = "⚠ could not switch target"
			}
			return nil, true
		}
		return cmd, true
	default:
		return nil, true
	}
}

func (s *resourceTypeScreen) runBuiltInCommand(m *model, command string) tea.Cmd {
	switch command {
	case "credentials":
		return m.openContextTable(contextTableCredentials)
	case "scope":
		return m.openContextTable(contextTableResources)
	case "aliases":
		return m.openContextTable(contextTableAliases)
	case "alias":
		m.status = "⚠ alias command expects: alias <alias> <resource-type-or-alias>"
		return nil
	case "q!":
		return tea.Quit
	default:
		return nil
	}
}

func (s *resourceTypeScreen) createResourceTypeAlias(m *model, alias, typeName string) tea.Cmd {
	if m.cfg.ResourceTypeAliases == nil {
		m.cfg.ResourceTypeAliases = make(map[string]string)
	}
	oldType, existed := m.cfg.ResourceTypeAliases[alias]
	m.cfg.ResourceTypeAliases[alias] = typeName
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		if existed {
			m.cfg.ResourceTypeAliases[alias] = oldType
		} else {
			delete(m.cfg.ResourceTypeAliases, alias)
		}
		_ = m.refreshContextRuntimeFromConfig()
		m.status = "⚠ could not create resource type alias: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.setItems(commandPaletteItems(resourceTypeItemsWithAliases(resourceTypeOnlyItems(s.items), m.contextIndex.ResourceTypeAliases)))
	s.prompt.SetValue("")
	s.refreshPromptCompletions(m)
	m.status = "created resource type alias " + alias + " -> " + typeName
	return nil
}

// helpBindings is the prompt set: completion cycle, completion accept, submit,
// and cancel. Browser hotkeys are gated to no-ops here, so they're omitted.
// help/quit are unioned in by footerView.
func (s *resourceTypeScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.keys.Up, m.keys.Down, promptCompleteHelpBinding, m.keys.Select, m.keys.Back}
}

func (s *resourceTypeScreen) view(m *model) string {
	return strings.Join(tuishell.PromptBox(s.promptLine(), max(2, m.width), tuishell.BoxStyle{BorderColor: paletteBorderColor}), "\n")
}

func (s *resourceTypeScreen) promptLine() string {
	text := s.prompt.Value()
	ghost := s.prompt.Ghost()
	if ghost != "" {
		ghost = dimStyle.Render(ghost)
	}
	return fmt.Sprintf("🥩> %s_%s", text, ghost)
}

func (s *resourceTypeScreen) refreshPromptCompletions(m *model) {
	s.prompt.SetCompletions(s.promptCompletions(m, s.prompt.Value()))
}

func (s *resourceTypeScreen) setItems(items []list.Item) {
	s.items = append(s.items[:0], items...)
}

func resourceTypeOnlyItems(items []list.Item) []list.Item {
	out := make([]list.Item, 0, len(items))
	for _, item := range items {
		if rt, ok := item.(resourceTypeItem); ok {
			rt.aliases = nil
			out = append(out, rt)
		}
	}
	return out
}
