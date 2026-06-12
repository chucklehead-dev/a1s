package metrics

// Resolve owns the metrics catalog's merge, validation, and template
// compilation — one function so the startup warnings and the runtime behavior
// cannot drift (the appkeys.Validate precedent). The validation posture mirrors
// keybindings: a partial or broken section degrades chart-wise, never takes the
// app down. Warnings are surfaced at startup beside the keybindings warnings.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// Resolve merges the user's metrics section over the embedded built-ins and
// validates every produced view, returning the resolved catalog and a list of
// human-readable warnings (one per dropped/ignored item). The embedded built-ins
// must resolve warning-free (a unit test pins it); user warnings are advisory.
//
// Merge semantics (per type, named-view override + append):
//   - start from the built-in views for the type;
//   - a user view whose name matches a built-in replaces it wholly;
//   - a new name appends after the built-ins in declaration order;
//   - a user view with charts: [] removes the same-named view (suppression).
//
// custom: does not merge — there are no built-in custom views — it is validated
// and used as-is.
func Resolve(builtin, user config.MetricsSettings) (Catalog, []string) {
	var warnings []string
	cat := Catalog{
		views:  make(map[string][]ResolvedView),
		custom: make(map[string]ResolvedView),
	}

	// Per-type views: the union of built-in types and user-mentioned types, in
	// a deterministic order so warnings are stable.
	for _, typeName := range mergedTypeNames(builtin, user) {
		merged := mergeTypeViews(builtin.Views[typeName], user.Views[typeName])
		resolved, ws := resolveViewList(typeName, merged, false)
		warnings = append(warnings, ws...)
		if len(resolved) > 0 {
			cat.views[typeName] = resolved
		}
	}

	// Custom views: validated as-is, named by their map key.
	for _, name := range sortedKeys(user.Custom) {
		view := user.Custom[name]
		view.Name = name // the map key names a custom view
		rv, ws, ok := resolveView("custom view", name, view, true)
		warnings = append(warnings, ws...)
		if ok {
			cat.custom[name] = rv
		}
	}

	return cat, warnings
}

// mergedTypeNames returns the union of built-in and user type names, sorted.
func mergedTypeNames(builtin, user config.MetricsSettings) []string {
	seen := make(map[string]struct{})
	for t := range builtin.Views {
		seen[t] = struct{}{}
	}
	for t := range user.Views {
		seen[t] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for t := range seen {
		names = append(names, t)
	}
	sort.Strings(names)
	return names
}

// mergeTypeViews applies the user's per-type view list over the built-ins:
// same name replaces, new name appends, charts:[] suppresses. The result is the
// ordered list of pre-validation MetricViews to resolve.
func mergeTypeViews(builtins, users []config.MetricView) []config.MetricView {
	// Index user views by name; track suppressions (charts explicitly []).
	userByName := make(map[string]config.MetricView, len(users))
	suppressed := make(map[string]bool, len(users))
	var appended []config.MetricView
	seenBuiltinName := make(map[string]bool, len(builtins))
	for _, b := range builtins {
		seenBuiltinName[b.Name] = true
	}
	userSeen := make(map[string]bool, len(users))
	for _, u := range users {
		if userSeen[u.Name] {
			continue // duplicate within the user list; first wins (warned in resolve)
		}
		userSeen[u.Name] = true
		if u.Charts != nil && len(u.Charts) == 0 {
			suppressed[u.Name] = true
			continue
		}
		if seenBuiltinName[u.Name] {
			userByName[u.Name] = u // replaces the built-in of the same name
			continue
		}
		appended = append(appended, u) // new name, appended after built-ins
	}

	out := make([]config.MetricView, 0, len(builtins)+len(appended))
	for _, b := range builtins {
		if suppressed[b.Name] {
			continue
		}
		if u, ok := userByName[b.Name]; ok {
			out = append(out, u)
			continue
		}
		out = append(out, b)
	}
	return append(out, appended...)
}

// resolveViewList resolves a type's merged view list, deduping view names
// (first wins). custom is false here (these are type views).
func resolveViewList(typeName string, views []config.MetricView, custom bool) ([]ResolvedView, []string) {
	var out []ResolvedView
	var warnings []string
	seen := make(map[string]bool, len(views))
	for _, v := range views {
		name := strings.TrimSpace(v.Name)
		if !validViewName(name) {
			warnings = append(warnings, fmt.Sprintf("metrics: type %q view name %q is empty or malformed (lowercase token [a-z0-9][a-z0-9_-]*); view dropped", typeName, v.Name))
			continue
		}
		if seen[name] {
			warnings = append(warnings, fmt.Sprintf("metrics: type %q has a duplicate view %q; later occurrence dropped", typeName, name))
			continue
		}
		seen[name] = true
		rv, ws, ok := resolveView(fmt.Sprintf("type %q", typeName), name, v, custom)
		warnings = append(warnings, ws...)
		if ok {
			out = append(out, rv)
		}
	}
	return out, warnings
}

// resolveView validates one view: name, range, and 1..4 charts. A view whose
// charts all drop yields ok=false (it is removed; for a type that empties the
// type uncatalogues). custom drops charts that use row tokens.
func resolveView(context, name string, v config.MetricView, custom bool) (ResolvedView, []string, bool) {
	var warnings []string
	if !validViewName(name) {
		warnings = append(warnings, fmt.Sprintf("metrics: %s view name %q is empty or malformed; view dropped", context, name))
		return ResolvedView{}, warnings, false
	}

	rangeIx := DefaultRange
	if v.Range != "" {
		if ix, ok := rangeIndexByLabel(v.Range); ok {
			rangeIx = ix
		} else {
			warnings = append(warnings, fmt.Sprintf("metrics: %s view %q range %q is not a ladder label (1h|3h|24h|7d); opening at 1h", context, name, v.Range))
		}
	}

	charts := v.Charts
	if len(charts) > MaxChartsPerView {
		warnings = append(warnings, fmt.Sprintf("metrics: %s view %q has %d charts; truncated to the first %d", context, name, len(charts), MaxChartsPerView))
		charts = charts[:MaxChartsPerView]
	}

	var resolved []ResolvedChart
	for i, ch := range charts {
		rc, ws, ok := resolveChart(context, name, i, v.Namespace, ch, custom)
		warnings = append(warnings, ws...)
		if ok {
			resolved = append(resolved, rc)
		}
	}
	if len(resolved) == 0 {
		warnings = append(warnings, fmt.Sprintf("metrics: %s view %q has no usable charts; view dropped", context, name))
		return ResolvedView{}, warnings, false
	}
	return ResolvedView{Name: name, RangeIx: rangeIx, Charts: resolved}, warnings, true
}

// resolveChart validates one chart: required metric/stat/namespace, a known
// stat, a valid period override, and known dimension tokens. A failure drops
// the chart with a warning.
func resolveChart(context, view string, idx int, viewNS string, ch config.MetricChart, custom bool) (ResolvedChart, []string, bool) {
	var warnings []string
	where := fmt.Sprintf("%s view %q chart %d", context, view, idx)

	metric := strings.TrimSpace(ch.Metric)
	if metric == "" {
		warnings = append(warnings, fmt.Sprintf("metrics: %s has no metric; chart dropped", where))
		return ResolvedChart{}, warnings, false
	}
	stat := strings.TrimSpace(ch.Stat)
	if stat == "" {
		warnings = append(warnings, fmt.Sprintf("metrics: %s (%s) has no stat; chart dropped", where, metric))
		return ResolvedChart{}, warnings, false
	}
	if !validStat(stat) {
		warnings = append(warnings, fmt.Sprintf("metrics: %s (%s) stat %q is not a valid statistic; chart dropped", where, metric, stat))
		return ResolvedChart{}, warnings, false
	}
	namespace := strings.TrimSpace(ch.Namespace)
	if namespace == "" {
		namespace = strings.TrimSpace(viewNS)
	}
	if namespace == "" {
		warnings = append(warnings, fmt.Sprintf("metrics: %s (%s) has no namespace (view or chart); chart dropped", where, metric))
		return ResolvedChart{}, warnings, false
	}

	period := ch.Period
	if period != 0 {
		if period < 60 || period%60 != 0 {
			warnings = append(warnings, fmt.Sprintf("metrics: %s (%s) period %d must be >=60 and a multiple of 60; using the range-derived period", where, metric, period))
			period = 0
		}
	}

	dims, ok, dimWarnings := resolveDims(where, metric, ch.Dimensions, custom)
	warnings = append(warnings, dimWarnings...)
	if !ok {
		return ResolvedChart{}, warnings, false
	}

	label := strings.TrimSpace(ch.Label)
	if label == "" {
		label = metric
	}
	return ResolvedChart{
		Label:      label,
		Namespace:  namespace,
		Metric:     metric,
		Stat:       stat,
		Period:     period,
		Dimensions: dims,
	}, warnings, true
}

// resolveDims validates a chart's dimension templates: every {token} must be
// known, and a custom view may not use row tokens (no row to derive from). The
// dimensions are returned in sorted name order for deterministic queries.
func resolveDims(where, metric string, dims map[string]string, custom bool) ([]ResolvedDim, bool, []string) {
	var warnings []string
	names := make([]string, 0, len(dims))
	for n := range dims {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]ResolvedDim, 0, len(names))
	for _, name := range names {
		template := dims[name]
		for _, tok := range tokensIn(template) {
			_, isRow := rowTokens[tok]
			_, isScope := scopeTokens[tok]
			if !isRow && !isScope {
				warnings = append(warnings, fmt.Sprintf("metrics: %s (%s) dimension %q uses unknown token {%s}; chart dropped", where, metric, name, tok))
				return nil, false, warnings
			}
			if custom && isRow {
				warnings = append(warnings, fmt.Sprintf("metrics: %s (%s) dimension %q uses row token {%s} in a custom view (no row to derive from); chart dropped", where, metric, name, tok))
				return nil, false, warnings
			}
		}
		out = append(out, ResolvedDim{Name: name, Template: template})
	}
	return out, true, warnings
}

// tokensIn extracts the {token} names from a template string.
func tokensIn(s string) []string {
	var toks []string
	for {
		open := strings.IndexByte(s, '{')
		if open < 0 {
			return toks
		}
		close := strings.IndexByte(s[open:], '}')
		if close < 0 {
			return toks
		}
		toks = append(toks, s[open+1:open+close])
		s = s[open+close+1:]
	}
}

// validViewName enforces the lowercase token shape [a-z0-9][a-z0-9_-]*.
func validViewName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			// always allowed
		case (r == '_' || r == '-') && i > 0:
			// allowed after the first character
		default:
			return false
		}
	}
	return true
}

// validStat reports whether s is a recognized CloudWatch statistic: one of the
// named aggregates, or a pNN(.N) / tmNN(.N) percentile/trimmed-mean form.
func validStat(s string) bool {
	switch s {
	case "Average", "Sum", "Minimum", "Maximum", "SampleCount":
		return true
	}
	return validPercentileStat(s, "p") || validPercentileStat(s, "tm")
}

// validPercentileStat checks a pNN(.N) / tmNN(.N) form: the prefix, then 1..3
// digits, then an optional .digits fraction, all <= 100.
func validPercentileStat(s, prefix string) bool {
	if !strings.HasPrefix(s, prefix) {
		return false
	}
	rest := s[len(prefix):]
	if rest == "" {
		return false
	}
	intPart, fracPart, hasFrac := strings.Cut(rest, ".")
	if intPart == "" || !allDigits(intPart) {
		return false
	}
	if hasFrac && (fracPart == "" || !allDigits(fracPart)) {
		return false
	}
	// Reject obviously out-of-range integer parts (>100) cheaply.
	if len(intPart) > 3 {
		return false
	}
	return true
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) > 0
}

// rangeIndexByLabel maps a ladder label to its index in Ranges.
func rangeIndexByLabel(label string) (int, bool) {
	for i, r := range Ranges {
		if r.Label == label {
			return i, true
		}
	}
	return 0, false
}

// sortedKeys returns a map's keys, sorted (deterministic iteration for stable
// warnings).
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
