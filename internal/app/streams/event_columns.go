package streams

// The CloudTrail event-column catalog for the trail-shaped pane tables (the
// `H` history pane and the `:changes` watch feed). Each field projects one
// table cell from a StreamEvent. The catalog is derived from what trail events
// actually carry: the top-level StreamEvent fields (timestamp, event name,
// username, resources) plus the richer fields parsed lazily out of the raw
// CloudTrailEvent document (region, source IP, error code, event source, user
// agent, read-only). Logs panes are excluded — they stay two-column.

import (
	"encoding/json"
	"strings"
)

// EventColumn is one selectable CloudTrail field. ID is the stable identity
// persisted/compared; Title is the table header; Default marks the columns the
// trail pane shows before any selection. Time and Event Name are required (the
// table is meaningless without them) so they are never unselected.
type EventColumn struct {
	ID       string
	Title    string
	Default  bool
	Required bool
}

// EventColumnCatalog is the ordered catalog of trail event fields. Order here
// is the catalog's natural order in the picker; the trail pane's default
// projection is the Default subset in this order.
var EventColumnCatalog = []EventColumn{
	{ID: "time", Title: "Timestamp", Default: true, Required: true},
	{ID: "event", Title: "Event Name", Default: true, Required: true},
	{ID: "user", Title: "Username", Default: true},
	{ID: "region", Title: "Region", Default: false},
	{ID: "source_ip", Title: "Source IP", Default: false},
	{ID: "event_source", Title: "Event Source", Default: false},
	{ID: "error", Title: "Error Code", Default: false},
	{ID: "resources", Title: "Resources", Default: false},
	{ID: "user_agent", Title: "User Agent", Default: false},
	{ID: "read_only", Title: "Read Only", Default: false},
}

// DefaultEventColumnIDs is the trail pane's column selection before any pick:
// time, event name, username — the historical Timestamp | Actor | Summary
// shape, now expressed over the catalog.
func DefaultEventColumnIDs() []string {
	out := make([]string, 0, len(EventColumnCatalog))
	for _, c := range EventColumnCatalog {
		if c.Default {
			out = append(out, c.ID)
		}
	}
	return out
}

// EventColumnByID looks a catalog entry up by ID.
func EventColumnByID(id string) (EventColumn, bool) {
	for _, c := range EventColumnCatalog {
		if c.ID == id {
			return c, true
		}
	}
	return EventColumn{}, false
}

// trailEventDoc is the subset of the CloudTrailEvent JSON document the catalog
// reads for fields not carried on StreamEvent's top level. Decoded lazily, once
// per cell projection — the documents are small management-event records.
type trailEventDoc struct {
	AwsRegion       string `json:"awsRegion"`
	SourceIPAddress string `json:"sourceIPAddress"`
	EventSource     string `json:"eventSource"`
	ErrorCode       string `json:"errorCode"`
	UserAgent       string `json:"userAgent"`
	ReadOnly        *bool  `json:"readOnly"`
}

// EventCell projects one catalog field's display value from an event. Fields
// not on the StreamEvent top level are read from the raw CloudTrailEvent
// document (parsed once, supplied by the caller to avoid re-decoding per cell).
func eventCell(id string, e StreamEvent, doc trailEventDoc) string {
	switch id {
	case "time":
		return e.Timestamp.UTC().Format("2006-01-02 15:04:05")
	case "event":
		return e.Summary
	case "user":
		return e.Actor
	case "region":
		return doc.AwsRegion
	case "source_ip":
		return doc.SourceIPAddress
	case "event_source":
		return doc.EventSource
	case "error":
		return doc.ErrorCode
	case "resources":
		return joinResources(e.Resources)
	case "user_agent":
		return doc.UserAgent
	case "read_only":
		if doc.ReadOnly == nil {
			return ""
		}
		if *doc.ReadOnly {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// parseTrailDoc decodes the raw CloudTrailEvent document for the catalog's
// non-top-level fields. A blank or invalid document yields the zero doc (those
// cells render empty), never an error — the pane stays render-only.
func parseTrailDoc(raw string) trailEventDoc {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return trailEventDoc{}
	}
	var doc trailEventDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return trailEventDoc{}
	}
	return doc
}

// joinResources renders the event's typed resources as a compact cell:
// the resource names joined by ", " (type is dropped — it duplicates the
// browse type context). Empty when the event carries no resources.
func joinResources(rs []EventResource) string {
	if len(rs) == 0 {
		return ""
	}
	names := make([]string, 0, len(rs))
	for _, r := range rs {
		if r.Name != "" {
			names = append(names, r.Name)
		}
	}
	return strings.Join(names, ", ")
}

// NormalizeEventColumnIDs returns the catalog-valid subset of ids in the given
// order, with the required columns forced in (prepended in catalog order if a
// caller dropped them). Unknown ids are discarded. This is the gate every
// applied selection passes through so the table can never lose Time/Event Name.
func NormalizeEventColumnIDs(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if _, ok := EventColumnByID(id); !ok {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	// Force required columns in catalog order at the front when missing.
	required := make([]string, 0, 2)
	for _, c := range EventColumnCatalog {
		if c.Required && !seen[c.ID] {
			required = append(required, c.ID)
		}
	}
	if len(required) == 0 {
		return out
	}
	return append(required, out...)
}
