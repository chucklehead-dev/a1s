package metrics

// Dimension template token resolution: literal-with-{token} substitution over a
// row identifier and scope values. The six row-derivation recipes are the
// former catalog.go deriveValue recipes, now exposed as token implementations;
// {region}/{accountId} come from the scope. A template that cannot resolve a
// token (recipe returns not-ok, or substitutes to empty) drops the whole chart
// from the batch — never queried bogus, never shown empty (the semantics
// preserved from the JSON-catalog era).

import "strings"

// ScopeTokens carries the scope-derived token values resolved app-side at open
// time: the origin scope's region/account (views:) or the active scope's
// (custom:). Empty values are legal only if no template references them.
type ScopeTokens struct {
	Region    string
	AccountID string
}

// resolveTemplate substitutes every {token} in a dimension template against the
// row identifier and scope. ok=false when any referenced token cannot resolve
// (the recipe rejects the identifier, or the result is empty) — the caller
// drops the chart. A template with no tokens is a literal and always resolves.
func resolveTemplate(template, identifier string, scope ScopeTokens) (string, bool) {
	out := template
	for _, tok := range tokensIn(template) {
		value, ok := resolveToken(tok, identifier, scope)
		if !ok || value == "" {
			return "", false
		}
		out = strings.ReplaceAll(out, "{"+tok+"}", value)
	}
	if out == "" {
		return "", false
	}
	return out, true
}

// resolveToken resolves one token name to its value. Row tokens derive from the
// identifier; scope tokens read from scope.
func resolveToken(token, identifier string, scope ScopeTokens) (string, bool) {
	switch token {
	case TokenIdentifier:
		return identifier, identifier != ""
	case TokenQueueName:
		return queueName(identifier)
	case TokenARNFinalSeg:
		return arnFinalSegment(identifier)
	case TokenECSCluster:
		cluster, _, ok := ecsClusterService(identifier)
		return cluster, ok
	case TokenECSService:
		_, service, ok := ecsClusterService(identifier)
		return service, ok
	case TokenALBID:
		return albDimension(identifier)
	case TokenRegion:
		return scope.Region, scope.Region != ""
	case TokenAccountID:
		return scope.AccountID, scope.AccountID != ""
	}
	return "", false
}

// queueName is the SQS QueueName: the last path segment of the queue URL (the
// CloudControl identifier is the full https URL).
func queueName(identifier string) (string, bool) {
	if i := strings.LastIndexByte(identifier, '/'); i >= 0 {
		seg := identifier[i+1:]
		return seg, seg != ""
	}
	return identifier, identifier != ""
}

// arnFinalSegment returns the last ':' or '/' segment of an ARN's resource
// part. For "arn:aws:sns:us-east-1:123:my-topic" this is "my-topic".
func arnFinalSegment(value string) (string, bool) {
	if !strings.HasPrefix(value, "arn:") {
		// Not an ARN: the catalogued value may already be the bare name.
		return value, value != ""
	}
	parts := strings.SplitN(value, ":", 6)
	if len(parts) != 6 || parts[5] == "" {
		return "", false
	}
	resource := parts[5]
	cut := maxInt(strings.LastIndexByte(resource, '/'), strings.LastIndexByte(resource, ':'))
	segment := resource[cut+1:]
	return segment, segment != ""
}

// ecsClusterService splits an ECS service identifier into (cluster, service).
// CloudControl exposes the identifier either as "cluster|service" or as a
// service ARN "arn:aws:ecs:region:acct:service/cluster/service" (the older
// short form "arn:...:service/service" carries the default cluster).
func ecsClusterService(identifier string) (cluster, service string, ok bool) {
	if cluster, service, found := strings.Cut(identifier, "|"); found {
		return cluster, service, cluster != "" && service != ""
	}
	if strings.HasPrefix(identifier, "arn:") {
		parts := strings.SplitN(identifier, ":", 6)
		if len(parts) != 6 {
			return "", "", false
		}
		resource := strings.TrimPrefix(parts[5], "service/")
		segs := strings.Split(resource, "/")
		switch len(segs) {
		case 2:
			return segs[0], segs[1], segs[0] != "" && segs[1] != ""
		case 1:
			return "default", segs[0], segs[0] != ""
		}
	}
	return "", "", false
}

// albDimension returns the ApplicationELB LoadBalancer dimension value
// ("app/<name>/<id>") from a load-balancer ARN
// "arn:aws:elasticloadbalancing:region:acct:loadbalancer/app/<name>/<id>".
func albDimension(identifier string) (string, bool) {
	const marker = ":loadbalancer/"
	if i := strings.Index(identifier, marker); i >= 0 {
		v := identifier[i+len(marker):]
		return v, v != ""
	}
	// Already the bare "app/name/id" form.
	if strings.HasPrefix(identifier, "app/") || strings.HasPrefix(identifier, "net/") {
		return identifier, true
	}
	return "", false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
