package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestContextTableGroupKeyPromptsFromMarkedRegionScopes(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	_ = m.contexts.UpdateTable(&m, spaceKey())
	m.contexts.Table.Tbl.SetCursor(1)
	_ = m.contexts.UpdateTable(&m, spaceKey())

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'g', Text: "g"})

	if cmd == nil {
		t.Fatal("group prompt should return the alias input focus command")
	}
	if m.contexts.Table.Mode != contexts.TableModeGroupPrompt {
		t.Fatal("context table should enter group prompt mode")
	}
	want := []config.RegionScopeID{"east", "west"}
	if got := m.contexts.Table.GroupIDs; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("group members = %v, want %v", got, want)
	}
}

func TestContextTableGroupKeyUsesSelectedResourceWhenNoMarks(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.Table.Tbl.SetCursor(1)

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'g', Text: "g"})

	if got := m.contexts.Table.GroupIDs; len(got) != 1 || got[0] != "west" {
		t.Fatalf("group members = %v, want selected west", got)
	}
}

func TestContextTableGroupSubmitPersistsScopeAliasReservation(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	_ = m.contexts.UpdateTable(&m, spaceKey())
	m.contexts.Table.Tbl.SetCursor(1)
	_ = m.contexts.UpdateTable(&m, spaceKey())
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'g', Text: "g"})
	m.contexts.Table.Forms.Group.SetValue(contexts.GroupAliasField, "east-west")

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("group creation should complete synchronously")
	}
	if m.contexts.Table.Mode == contexts.TableModeGroupPrompt {
		t.Fatal("group prompt should close after create")
	}
	if !strings.Contains(m.status, "created group scope east-west") {
		t.Fatalf("status = %q, want created group scope", m.status)
	}
	ref, ok := m.contexts.Index.ScopeByAlias("east-west")
	if !ok || ref.Kind != config.ScopeKindGroup {
		t.Fatalf("created group alias did not resolve: ref=%#v ok=%v", ref, ok)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(stored.GroupScopes); got != 2 {
		t.Fatalf("stored group contexts = %d, want 2", got)
	}
	created := stored.GroupScopes[1]
	if created.ID != "east-west" || created.Alias != "east-west" {
		t.Fatalf("created group = %#v", created)
	}
	if got := created.RegionScopeIDs; len(got) != 2 || got[0] != "east" || got[1] != "west" {
		t.Fatalf("created group members = %v, want east/west", got)
	}
	foundReservation := false
	for _, reservation := range stored.ScopeAliasReservations {
		if reservation.Alias == "east-west" && reservation.OwnerKind == config.AliasOwnerGroupScope && reservation.OwnerID == "east-west" {
			foundReservation = true
		}
	}
	if !foundReservation {
		t.Fatalf("stored alias reservations missing east-west group owner: %#v", stored.ScopeAliasReservations)
	}
}

func TestContextTableGroupSubmitRejectsAliasConflict(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'g', Text: "g"})
	m.contexts.Table.Forms.Group.SetValue(contexts.GroupAliasField, "east")

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contexts.Table.Mode != contexts.TableModeGroupPrompt {
		t.Fatal("group prompt should stay open after alias conflict")
	}
	if !strings.Contains(m.status, "alias already exists") {
		t.Fatalf("status = %q, want alias conflict", m.status)
	}
	if got := len(m.cfg.GroupScopes); got != 1 {
		t.Fatalf("group contexts = %d, want unchanged", got)
	}
}
