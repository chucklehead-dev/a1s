package browse

// The browse cluster's async result messages. Handlers guard with
// Stamp.StaleFor against the model's live Snapshot; see the stale-guard
// recipe in docs/ARCHITECTURE.md.

// PageMsg delivers one page of ListResources results. Props holds the raw
// Properties JSON per id (usually just the primary identifier); the screen
// derives display cells from it + the selected columns. Stamp guards against
// stale pages (see Stamp.StaleFor); RowScope identifies the RegionScope that
// owns every returned row (group loads target one member per page, so it
// differs from the stamped group scope).
type PageMsg struct {
	Stamp     Stamp
	IDs       []string
	Props     []string
	Scopes    []Scope
	NextToken *string
	RowScope  Scope
}

// PageErrMsg reports a failed ListResources page load. Its stamp lets the
// handler clear the list's loading flag (and surface the error) ONLY for the
// current generation's page load — never for a stale one, and never confused
// with an unrelated loader's failure (which stays on the generic error path).
// RowScope identifies the member scope whose load failed.
type PageErrMsg struct {
	Stamp    Stamp
	RowScope Scope
	Err      error
}

// DetailReadyMsg delivers one streamed GetResource detail result from the
// fetcher's worker pool. The stamp's Gen/TypeName drop stale results; its
// Scope stays empty because details patch rows by Ref, not by browse target
// (group browses receive details for member scopes). JSON is the raw
// Properties JSON (empty on error). The list screen patches the matching row
// and the model re-arms WaitForDetail.
type DetailReadyMsg struct {
	Stamp      Stamp
	Scope      Scope // row scope of the resource
	Identifier string
	JSON       string
	Err        error
}

// Ref is the row identity this detail belongs to, falling back to the given
// scope for results whose producer did not know their row scope.
func (m DetailReadyMsg) Ref(fallback Scope) Ref {
	scope := m.Scope
	if scope.Empty() {
		scope = fallback
	}
	return Ref{Scope: scope, Identifier: m.Identifier}
}

// FilterDebouncedMsg commits the resource-list filter after a short pause in
// prompt input. Seq lets newer keystrokes invalidate older timers.
type FilterDebouncedMsg struct {
	Seq   int
	Query string
}

// SchemaColumnsMsg delivers the available column names parsed from a resource
// type's CloudFormation schema. TypeName + ScopeKey identify which type/scope
// it belongs to; Columns is the sorted top-level property names (nil if the
// schema was unavailable, in which case the picker falls back to observed
// keys).
type SchemaColumnsMsg struct {
	TypeName string
	ScopeKey string
	Columns  []string
}
