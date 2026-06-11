package testworld

// CloudControl mutation modeling: CreateResource / UpdateResource /
// DeleteResource issue request tokens tracked in a small in-memory table on
// MockServer (mutex-guarded, like errorHits), and GetResourceRequestStatus
// polls them to SUCCESS. Mutations rewrite the served world's rows
// copy-on-write under the same mutex, so a post-mutation refresh shows the
// change and previously returned page slices stay immutable.
//
// World.Mutation shapes the polling: InProgressPolls holds that many status
// polls at IN_PROGRESS before the terminal status, and a matching
// MutationFailure terminates FAILED (typed HandlerErrorCode + StatusMessage)
// instead of SUCCESS — failed mutations never rewrite the world's rows. Note
// one deliberate simplification: SUCCESSFUL mutations still rewrite rows at
// accept time, so a refresh DURING a shaped IN_PROGRESS window already shows
// the new state.
//
// CloudControl speaks awsJson1.0: wire keys ARE the generated
// cctypes.ProgressEvent field names, but the struct cannot be
// json.Marshal'ed directly — smithy timestamps are epoch-seconds numbers
// (encoding/json would emit RFC3339) and the generated types carry no
// omitempty tags (zero-value members would fabricate optional fields). The
// events are therefore BUILT from cctypes.ProgressEvent (operations and
// statuses are the generated enums) and mapped to wire keys beside each
// field read. Real cloudcontrol.Client round-trips in mock_test.go are the
// fidelity gate.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	cctypes "github.com/aws/aws-sdk-go-v2/service/cloudcontrol/types"
)

// mutationRequest is one issued mutation's polling state. fail, when set,
// terminates the mutation FAILED (with the typed error code and message)
// instead of SUCCESS.
type mutationRequest struct {
	event cctypes.ProgressEvent
	polls int
	fail  *MutationFailure
}

func (s *MockServer) createResource(w http.ResponseWriter, region string, params map[string]any) (int, string) {
	typeName := valueString(params, "TypeName")
	desired := valueString(params, "DesiredState")
	if typeName == "" || desired == "" {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidRequestException", "TypeName and DesiredState are required")
		return http.StatusBadRequest, "CreateResource missing TypeName/DesiredState"
	}
	if errFixture, ok := s.mockError("cloudcontrol", "CreateResource", scopeID(region), region, typeName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, "" // modeled fixture error — matched; see listResources.
	}
	var state map[string]any
	if err := json.Unmarshal([]byte(desired), &state); err != nil {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidRequestException", "DesiredState is not valid JSON")
		return http.StatusBadRequest, "CreateResource invalid DesiredState"
	}

	s.mu.Lock()
	identifier := valueString(state, s.schemaPrimaryIdentifier(typeName))
	if identifier == "" {
		// Real CloudControl mints a physical identifier when the desired
		// state omits the primary one (server-generated names).
		identifier = fmt.Sprintf("%s-created-%02d", shortTypeName(typeName), s.mutationSeq+1)
	}
	if _, exists := s.findDetailLocked(region, typeName, identifier); exists {
		s.mu.Unlock()
		writeAWSJSONError(w, http.StatusBadRequest, "AlreadyExistsException", "resource already exists")
		return http.StatusBadRequest, "CreateResource duplicate " + identifier
	}
	// A mutation shaped to fail never rewrites the world's rows.
	if s.mutationFailureLocked(cctypes.OperationCreate, typeName) == nil {
		s.applyCreateLocked(region, typeName, identifier, desired)
	}
	event := s.registerMutationLocked(cctypes.OperationCreate, typeName, identifier, desired)
	s.mu.Unlock()

	writeAWSJSON(w, map[string]any{"ProgressEvent": progressEventWire(event)})
	return http.StatusOK, ""
}

func (s *MockServer) updateResource(w http.ResponseWriter, region string, params map[string]any) (int, string) {
	typeName := valueString(params, "TypeName")
	identifier := valueString(params, "Identifier")
	patchDocument := valueString(params, "PatchDocument")
	if typeName == "" || identifier == "" || patchDocument == "" {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidRequestException", "TypeName, Identifier, and PatchDocument are required")
		return http.StatusBadRequest, "UpdateResource missing required fields"
	}
	if errFixture, ok := s.mockError("cloudcontrol", "UpdateResource", scopeID(region), region, typeName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, "" // modeled fixture error — matched.
	}

	s.mu.Lock()
	detail, ok := s.findDetailLocked(region, typeName, identifier)
	if !ok {
		s.mu.Unlock()
		writeAWSJSONError(w, http.StatusNotFound, "ResourceNotFoundException", "resource not found")
		return http.StatusNotFound, "UpdateResource unknown resource " + identifier
	}
	updated, err := applyJSONPatch(detail.Properties, patchDocument)
	if err != nil {
		s.mu.Unlock()
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidRequestException", "PatchDocument could not be applied: "+err.Error())
		return http.StatusBadRequest, "UpdateResource bad patch: " + err.Error()
	}
	// A mutation shaped to fail never rewrites the world's rows.
	if s.mutationFailureLocked(cctypes.OperationUpdate, typeName) == nil {
		s.applyUpdateLocked(region, typeName, identifier, updated)
	}
	event := s.registerMutationLocked(cctypes.OperationUpdate, typeName, identifier, updated)
	s.mu.Unlock()

	writeAWSJSON(w, map[string]any{"ProgressEvent": progressEventWire(event)})
	return http.StatusOK, ""
}

func (s *MockServer) deleteResource(w http.ResponseWriter, region string, params map[string]any) (int, string) {
	typeName := valueString(params, "TypeName")
	identifier := valueString(params, "Identifier")
	if typeName == "" || identifier == "" {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidRequestException", "TypeName and Identifier are required")
		return http.StatusBadRequest, "DeleteResource missing required fields"
	}
	if errFixture, ok := s.mockError("cloudcontrol", "DeleteResource", scopeID(region), region, typeName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, "" // modeled fixture error — matched.
	}

	s.mu.Lock()
	if _, ok := s.findDetailLocked(region, typeName, identifier); !ok {
		s.mu.Unlock()
		writeAWSJSONError(w, http.StatusNotFound, "ResourceNotFoundException", "resource not found")
		return http.StatusNotFound, "DeleteResource unknown resource " + identifier
	}
	// A mutation shaped to fail never rewrites the world's rows.
	if s.mutationFailureLocked(cctypes.OperationDelete, typeName) == nil {
		s.applyDeleteLocked(region, typeName, identifier)
	}
	// Delete events carry no ResourceModel: there is no resulting state.
	event := s.registerMutationLocked(cctypes.OperationDelete, typeName, identifier, "")
	s.mu.Unlock()

	writeAWSJSON(w, map[string]any{"ProgressEvent": progressEventWire(event)})
	return http.StatusOK, ""
}

func (s *MockServer) getResourceRequestStatus(w http.ResponseWriter, params map[string]any) (int, string) {
	token := valueString(params, "RequestToken")
	s.mu.Lock()
	request, ok := s.mutationRequests[token]
	if !ok {
		s.mu.Unlock()
		writeAWSJSONError(w, http.StatusNotFound, "RequestTokenNotFoundException", "request token not found")
		return http.StatusNotFound, "GetResourceRequestStatus unknown token " + token
	}
	request.polls++
	// Successful mutations already rewrote the world's rows at accept time
	// (see the file comment); with no shaping the first status poll reports
	// the terminal SUCCESS. World.Mutation.InProgressPolls keeps that many
	// polls IN_PROGRESS first, and a matched MutationFailure terminates
	// FAILED with the typed handler error instead.
	event := request.event
	switch {
	case request.polls <= s.shapedInProgressPollsLocked():
		event.OperationStatus = cctypes.OperationStatusInProgress
	case request.fail != nil:
		event.OperationStatus = cctypes.OperationStatusFailed
		event.ErrorCode = cctypes.HandlerErrorCode(request.fail.ErrorCode)
		event.StatusMessage = aws.String(request.fail.Message)
	default:
		event.OperationStatus = cctypes.OperationStatusSuccess
	}
	event.EventTime = aws.Time(time.Now().UTC())
	s.mu.Unlock()

	writeAWSJSON(w, map[string]any{"ProgressEvent": progressEventWire(event)})
	return http.StatusOK, ""
}

// shapedInProgressPollsLocked reads the world's IN_PROGRESS poll budget.
// Caller holds mu.
func (s *MockServer) shapedInProgressPollsLocked() int {
	if s.world.Mutation == nil {
		return 0
	}
	return s.world.Mutation.InProgressPolls
}

// mutationFailureLocked finds the shaping failure matching one accepted
// mutation, if any. Caller holds mu.
func (s *MockServer) mutationFailureLocked(operation cctypes.Operation, typeName string) *MutationFailure {
	if s.world.Mutation == nil {
		return nil
	}
	for i, failure := range s.world.Mutation.Failures {
		if failure.Operation != string(operation) {
			continue
		}
		if failure.TypeName != "" && failure.TypeName != typeName {
			continue
		}
		return &s.world.Mutation.Failures[i]
	}
	return nil
}

// registerMutationLocked mints the request token, records the polling entry,
// and returns the accepted (IN_PROGRESS) event. Caller holds mu.
func (s *MockServer) registerMutationLocked(operation cctypes.Operation, typeName, identifier, resourceModel string) cctypes.ProgressEvent {
	s.mutationSeq++
	event := cctypes.ProgressEvent{
		Operation:       operation,
		OperationStatus: cctypes.OperationStatusInProgress,
		TypeName:        aws.String(typeName),
		Identifier:      aws.String(identifier),
		RequestToken:    aws.String(fmt.Sprintf("mock-request-%03d", s.mutationSeq)),
		EventTime:       aws.Time(time.Now().UTC()),
	}
	if resourceModel != "" {
		event.ResourceModel = aws.String(resourceModel)
	}
	if s.mutationRequests == nil {
		s.mutationRequests = map[string]*mutationRequest{}
	}
	s.mutationRequests[aws.ToString(event.RequestToken)] = &mutationRequest{
		event: event,
		fail:  s.mutationFailureLocked(operation, typeName),
	}
	return event
}

// progressEventWire maps a generated cctypes.ProgressEvent to awsJson1.0
// wire JSON; see the file comment for why json.Marshal cannot be used.
// Every key is the generated struct's field name, read right beside it.
func progressEventWire(event cctypes.ProgressEvent) map[string]any {
	out := map[string]any{}
	putString := func(key string, value *string) {
		if value != nil && *value != "" {
			out[key] = *value
		}
	}
	putString("Identifier", event.Identifier)
	putString("RequestToken", event.RequestToken)
	putString("TypeName", event.TypeName)
	putString("StatusMessage", event.StatusMessage)
	putString("ResourceModel", event.ResourceModel)
	if event.Operation != "" {
		out["Operation"] = string(event.Operation)
	}
	if event.OperationStatus != "" {
		out["OperationStatus"] = string(event.OperationStatus)
	}
	if event.ErrorCode != "" {
		out["ErrorCode"] = string(event.ErrorCode)
	}
	if event.EventTime != nil {
		out["EventTime"] = float64(event.EventTime.Unix())
	}
	if event.RetryAfter != nil {
		out["RetryAfter"] = float64(event.RetryAfter.Unix())
	}
	return out
}

// ---- world row rewrites (copy-on-write, caller holds mu) ----------------

func (s *MockServer) findDetailLocked(region, typeName, identifier string) (Detail, bool) {
	for _, detail := range s.world.Details {
		if detail.Region == region && detail.TypeName == typeName && detail.Identifier == identifier {
			return detail, true
		}
	}
	return Detail{}, false
}

func (s *MockServer) findListPageLocked(region, typeName, pageToken string) (ListPage, bool) {
	for _, page := range s.world.ListResources {
		if page.Region == region && page.TypeName == typeName && page.PageToken == pageToken {
			return page, true
		}
	}
	return ListPage{}, false
}

// applyCreateLocked appends the detail and a list row on the chain's LAST
// page (the one without a NextPageToken), so paginated worlds surface the
// new row where a full refresh ends up.
func (s *MockServer) applyCreateLocked(region, typeName, identifier, properties string) {
	s.world.Details = append(s.world.Details, Detail{
		Scope:      scopeID(region),
		AccountID:  firstAccount(s.world).ID,
		Region:     region,
		TypeName:   typeName,
		Identifier: identifier,
		Properties: properties,
	})
	row := Resource{Identifier: identifier, Properties: properties}
	for i := len(s.world.ListResources) - 1; i >= 0; i-- {
		page := s.world.ListResources[i]
		if page.Region == region && page.TypeName == typeName && page.NextPageToken == "" {
			fresh := make([]Resource, 0, len(page.Resources)+1)
			fresh = append(fresh, page.Resources...)
			fresh = append(fresh, row)
			s.world.ListResources[i].Resources = fresh
			return
		}
	}
	s.world.ListResources = append(s.world.ListResources, ListPage{
		Scope:     scopeID(region),
		AccountID: firstAccount(s.world).ID,
		Region:    region,
		TypeName:  typeName,
		Resources: []Resource{row},
	})
}

func (s *MockServer) applyUpdateLocked(region, typeName, identifier, properties string) {
	for i, detail := range s.world.Details {
		if detail.Region == region && detail.TypeName == typeName && detail.Identifier == identifier {
			s.world.Details[i].Properties = properties
		}
	}
	for i, page := range s.world.ListResources {
		if page.Region != region || page.TypeName != typeName {
			continue
		}
		fresh := make([]Resource, len(page.Resources))
		for j, row := range page.Resources {
			if row.Identifier == identifier {
				row = refreshListRow(row, properties)
			}
			fresh[j] = row
		}
		s.world.ListResources[i].Resources = fresh
	}
}

func (s *MockServer) applyDeleteLocked(region, typeName, identifier string) {
	details := make([]Detail, 0, len(s.world.Details))
	for _, detail := range s.world.Details {
		if detail.Region == region && detail.TypeName == typeName && detail.Identifier == identifier {
			continue
		}
		details = append(details, detail)
	}
	s.world.Details = details
	for i, page := range s.world.ListResources {
		if page.Region != region || page.TypeName != typeName {
			continue
		}
		fresh := make([]Resource, 0, len(page.Resources))
		for _, row := range page.Resources {
			if row.Identifier == identifier {
				continue
			}
			fresh = append(fresh, row)
		}
		s.world.ListResources[i].Resources = fresh
	}
}

// refreshListRow re-derives a sparse list row from the updated full
// properties: keys the row already shows get the new values, keys the
// update removed disappear.
func refreshListRow(row Resource, properties string) Resource {
	var sparse map[string]any
	if err := json.Unmarshal([]byte(row.Properties), &sparse); err != nil {
		return row
	}
	var full map[string]any
	if err := json.Unmarshal([]byte(properties), &full); err != nil {
		return row
	}
	for key := range sparse {
		if value, ok := full[key]; ok {
			sparse[key] = value
		} else {
			delete(sparse, key)
		}
	}
	row.Properties = mustJSON(sparse)
	return row
}

// schemaPrimaryIdentifier resolves a type's primary identifier property
// name from the world's schema fixture ("/properties/BucketName" →
// "BucketName"). Schemas are immutable, but callers already hold mu.
func (s *MockServer) schemaPrimaryIdentifier(typeName string) string {
	for _, schema := range s.world.Schemas {
		if schema.TypeName != typeName {
			continue
		}
		var doc struct {
			PrimaryIdentifier []string `json:"primaryIdentifier"`
		}
		if err := json.Unmarshal([]byte(schema.Schema), &doc); err != nil || len(doc.PrimaryIdentifier) == 0 {
			return ""
		}
		return strings.TrimPrefix(doc.PrimaryIdentifier[0], "/properties/")
	}
	return ""
}

// ---- RFC 6902 subset ------------------------------------------------------

type jsonPatchOp struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
}

// applyJSONPatch applies the patch subset the app's edit flow emits — add,
// replace, remove over object paths (RFC 6901 pointers with ~0/~1
// unescaping). Array element addressing is not modeled; replace on a
// missing key behaves as add (the mock is lenient where real handlers
// would reject).
func applyJSONPatch(properties, patchDocument string) (string, error) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(properties), &doc); err != nil {
		return "", fmt.Errorf("resource properties: %w", err)
	}
	var ops []jsonPatchOp
	if err := json.Unmarshal([]byte(patchDocument), &ops); err != nil {
		return "", fmt.Errorf("patch document: %w", err)
	}
	for _, op := range ops {
		segments, err := pointerSegments(op.Path)
		if err != nil {
			return "", err
		}
		parent, key, err := resolvePatchParent(doc, segments)
		if err != nil {
			return "", err
		}
		switch op.Op {
		case "add", "replace":
			var value any
			if err := json.Unmarshal(op.Value, &value); err != nil {
				return "", fmt.Errorf("patch value for %s: %w", op.Path, err)
			}
			parent[key] = value
		case "remove":
			delete(parent, key)
		default:
			return "", fmt.Errorf("unsupported patch op %q", op.Op)
		}
	}
	out, err := json.Marshal(doc)
	return string(out), err
}

func pointerSegments(path string) ([]string, error) {
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("invalid JSON pointer %q", path)
	}
	raw := strings.Split(path[1:], "/")
	segments := make([]string, len(raw))
	for i, segment := range raw {
		segment = strings.ReplaceAll(segment, "~1", "/")
		segments[i] = strings.ReplaceAll(segment, "~0", "~")
	}
	return segments, nil
}

func resolvePatchParent(doc map[string]any, segments []string) (map[string]any, string, error) {
	if len(segments) == 0 {
		return nil, "", fmt.Errorf("empty JSON pointer")
	}
	parent := doc
	for _, segment := range segments[:len(segments)-1] {
		child, ok := parent[segment].(map[string]any)
		if !ok {
			return nil, "", fmt.Errorf("pointer segment %q does not address an object", segment)
		}
		parent = child
	}
	return parent, segments[len(segments)-1], nil
}
