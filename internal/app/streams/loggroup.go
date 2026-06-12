package streams

import (
	"encoding/json"
	"sort"
	"strings"
)

// LogGroupFromProperties extracts a CloudWatch Logs log-group name from a
// resource's loaded properties JSON, for the types whose log group is NOT a
// fixed `/aws/<service>/<id>` convention but is configured in the resource
// state itself. It complements LogGroupForType: convention types resolve from
// the identifier alone (no fetch), while these need the full GetResource
// properties to be loaded.
//
// It covers, among others:
//   - Step Functions: LoggingConfiguration.Destinations[].CloudWatchLogsLogGroup.LogGroupArn
//   - ECS task definitions: ContainerDefinitions[].LogConfiguration.Options["awslogs-group"]
//   - API Gateway stages: AccessLogSettings.DestinationArn (a logs ARN)
//   - MWAA: LoggingConfiguration.<X>Logs.CloudWatchLogGroupArn
//   - Lambda/CodeBuild with a CUSTOM (non-default) log group set in config
//
// Rather than hard-code every nested path, it walks the decoded JSON and
// returns the first value it finds under a key that names a log group:
// a *Name field is used verbatim; a *Arn field has its group name parsed out;
// the ECS "awslogs-group" option is matched explicitly. Returns ok=false when
// the properties carry no recognisable log-group reference.
func LogGroupFromProperties(rawJSON string) (string, bool) {
	raw := strings.TrimSpace(rawJSON)
	if raw == "" {
		return "", false
	}
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return "", false
	}
	return walkForLogGroup(decoded)
}

// walkForLogGroup recursively searches a decoded JSON value for a log-group
// reference, returning the first match in a deterministic depth-first walk.
// Go map iteration order is randomized, so both the field scan and the nested
// recursion iterate keys in sorted order — a resource whose properties carry
// MULTIPLE log-group references (e.g. MWAA's several <X>Logs.CloudWatchLogGroupArn
// fields) resolves to the same stable winner across repeated `l` presses.
// Name fields win over Arn fields at the same object so a plain group name is
// preferred to one parsed from an ARN.
func walkForLogGroup(v any) (string, bool) {
	switch node := v.(type) {
	case map[string]any:
		// First pass: direct log-group fields on THIS object (prefer names).
		if g, ok := logGroupFromObjectFields(node); ok {
			return g, true
		}
		// Second pass: recurse into nested objects/arrays in sorted key order.
		for _, key := range sortedKeys(node) {
			if g, ok := walkForLogGroup(node[key]); ok {
				return g, true
			}
		}
	case []any:
		for _, item := range node {
			if g, ok := walkForLogGroup(item); ok {
				return g, true
			}
		}
	}
	return "", false
}

// logGroupFromObjectFields checks the immediate string fields of one JSON object
// for a log-group reference, preferring an explicit group name over an ARN.
// Keys are scanned in sorted order so that an object carrying several matching
// fields resolves to the same field every time (the first name match, else the
// first ARN candidate, both in sorted-key order).
func logGroupFromObjectFields(obj map[string]any) (string, bool) {
	var arnCandidate string
	for _, key := range sortedKeys(obj) {
		s, ok := obj[key].(string)
		if !ok || s == "" {
			continue
		}
		lower := strings.ToLower(key)
		switch {
		case lower == "awslogs-group" || lower == "loggroupname" || lower == "loggroup":
			return s, true
		case strings.HasSuffix(lower, "loggroupname"):
			return s, true
		case strings.HasSuffix(lower, "loggrouparn") || (strings.Contains(lower, "loggroup") && strings.HasSuffix(lower, "arn")):
			if g, ok := logGroupFromARN(s); ok && arnCandidate == "" {
				arnCandidate = g
			}
		case lower == "destinationarn" && strings.Contains(s, ":log-group:"):
			if g, ok := logGroupFromARN(s); ok && arnCandidate == "" {
				arnCandidate = g
			}
		}
	}
	if arnCandidate != "" {
		return arnCandidate, true
	}
	return "", false
}

// sortedKeys returns the object's keys in ascending order so the walk is
// deterministic regardless of Go's randomized map iteration.
func sortedKeys(obj map[string]any) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// logGroupFromARN parses the log-group name out of a CloudWatch Logs ARN of the
// form arn:aws:logs:<region>:<acct>:log-group:<name>[:*]. Returns ok=false for a
// non-logs ARN or a malformed value.
func logGroupFromARN(arn string) (string, bool) {
	const marker = ":log-group:"
	i := strings.Index(arn, marker)
	if i < 0 {
		return "", false
	}
	name := arn[i+len(marker):]
	// Trim a trailing ":*" or ":log-stream:..." suffix CloudWatch ARNs carry.
	if j := strings.IndexByte(name, ':'); j >= 0 {
		name = name[:j]
	}
	if name == "" {
		return "", false
	}
	return name, true
}
