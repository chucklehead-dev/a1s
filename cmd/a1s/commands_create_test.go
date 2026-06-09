package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeResourceMutator records its arguments and returns canned tokens/errors so
// the create/delete/update command factories test without a live CloudControl
// client.
type fakeResourceMutator struct {
	createToken, createID, deleteToken, updateToken string
	createErr, deleteErr, updateErr                 error
	gotType, gotDesired, gotID, gotPatch            string
}

func (f *fakeResourceMutator) CreateResource(ctx context.Context, typeName, desired string) (string, string, error) {
	f.gotType, f.gotDesired = typeName, desired
	return f.createToken, f.createID, f.createErr
}

func (f *fakeResourceMutator) DeleteResource(ctx context.Context, typeName, id string) (string, error) {
	f.gotType, f.gotID = typeName, id
	return f.deleteToken, f.deleteErr
}

func (f *fakeResourceMutator) UpdateResource(ctx context.Context, typeName, id, patch string) (string, error) {
	f.gotType, f.gotID, f.gotPatch = typeName, id, patch
	return f.updateToken, f.updateErr
}

// fakeMutationWaiter records the token/deadline and returns a canned error.
type fakeMutationWaiter struct {
	err      error
	gotToken string
	gotMax   time.Duration
}

func (f *fakeMutationWaiter) Wait(ctx context.Context, token string, maxWait time.Duration) error {
	f.gotToken, f.gotMax = token, maxWait
	return f.err
}

func TestCreateResourceCmd_Success(t *testing.T) {
	mut := &fakeResourceMutator{createToken: "tok-1", createID: "id-1"}
	msg := createResourceCmd(mut, 7, "AWS::S3::Bucket", "111/us-east-1", `{"BucketName":"b"}`, "/tmp/a1s-create-x.yaml")()
	started, ok := msg.(mutationStartedMsg)
	if !ok {
		t.Fatalf("want mutationStartedMsg, got %T", msg)
	}
	if started.op != mutationCreate || started.gen != 7 || started.token != "tok-1" || started.identifier != "id-1" {
		t.Errorf("unexpected started msg: %+v", started)
	}
	if started.sourcePath != "/tmp/a1s-create-x.yaml" {
		t.Errorf("sourcePath not echoed: %q", started.sourcePath)
	}
	if mut.gotDesired != `{"BucketName":"b"}` {
		t.Errorf("desired state not forwarded: %q", mut.gotDesired)
	}
}

func TestCreateResourceCmd_Error(t *testing.T) {
	mut := &fakeResourceMutator{createErr: errors.New("AccessDenied")}
	msg := createResourceCmd(mut, 1, "T", "s", "{}", "/tmp/a1s-create-y.yaml")()
	e, ok := msg.(mutationStartErrMsg)
	if !ok {
		t.Fatalf("want mutationStartErrMsg, got %T", msg)
	}
	if e.op != mutationCreate || e.sourcePath != "/tmp/a1s-create-y.yaml" {
		t.Errorf("unexpected start-err msg: %+v", e)
	}
}

func TestDeleteResourceCmd_Success(t *testing.T) {
	mut := &fakeResourceMutator{deleteToken: "tok-d"}
	msg := deleteResourceCmd(mut, 3, "AWS::S3::Bucket", "111/us-east-1", "my-id")()
	started, ok := msg.(mutationStartedMsg)
	if !ok {
		t.Fatalf("want mutationStartedMsg, got %T", msg)
	}
	if started.op != mutationDelete || started.identifier != "my-id" || started.token != "tok-d" {
		t.Errorf("unexpected started msg: %+v", started)
	}
	if mut.gotID != "my-id" {
		t.Errorf("identifier not forwarded: %q", mut.gotID)
	}
}

func TestDeleteResourceCmd_Error(t *testing.T) {
	mut := &fakeResourceMutator{deleteErr: errors.New("boom")}
	msg := deleteResourceCmd(mut, 1, "T", "s", "id")()
	if _, ok := msg.(mutationStartErrMsg); !ok {
		t.Fatalf("want mutationStartErrMsg, got %T", msg)
	}
}

func TestUpdateResourceCmd_Success(t *testing.T) {
	mut := &fakeResourceMutator{updateToken: "tok-u"}
	patch := `[{"op":"replace","path":"/A","value":"y"}]`
	msg := updateResourceCmd(mut, 5, "AWS::S3::Bucket", "111/us-east-1", "my-id", patch, "/tmp/a1s-edit-x.yaml")()
	started, ok := msg.(mutationStartedMsg)
	if !ok {
		t.Fatalf("want mutationStartedMsg, got %T", msg)
	}
	if started.op != mutationUpdate || started.gen != 5 || started.identifier != "my-id" || started.token != "tok-u" {
		t.Errorf("unexpected started msg: %+v", started)
	}
	if started.sourcePath != "/tmp/a1s-edit-x.yaml" {
		t.Errorf("sourcePath not echoed: %q", started.sourcePath)
	}
	if mut.gotPatch != patch {
		t.Errorf("patch not forwarded: %q", mut.gotPatch)
	}
}

func TestUpdateResourceCmd_Error(t *testing.T) {
	mut := &fakeResourceMutator{updateErr: errors.New("ValidationException")}
	msg := updateResourceCmd(mut, 1, "T", "s", "id", "[]", "/tmp/a1s-edit-y.yaml")()
	e, ok := msg.(mutationStartErrMsg)
	if !ok {
		t.Fatalf("want mutationStartErrMsg, got %T", msg)
	}
	if e.op != mutationUpdate || e.sourcePath != "/tmp/a1s-edit-y.yaml" {
		t.Errorf("unexpected start-err msg: %+v", e)
	}
}

func TestAwaitMutationCmd_Success(t *testing.T) {
	w := &fakeMutationWaiter{}
	msg := awaitMutationCmd(w, mutationDelete, 4, "T", "s", "id", "tok", "")()
	done, ok := msg.(mutationDoneMsg)
	if !ok {
		t.Fatalf("want mutationDoneMsg, got %T", msg)
	}
	if done.err != nil || done.gen != 4 || done.identifier != "id" || done.op != mutationDelete {
		t.Errorf("unexpected done msg: %+v", done)
	}
	if w.gotToken != "tok" {
		t.Errorf("token not forwarded: %q", w.gotToken)
	}
	if w.gotMax != mutationWaitTimeout {
		t.Errorf("maxWait = %v, want %v", w.gotMax, mutationWaitTimeout)
	}
}

func TestAwaitMutationCmd_Failure(t *testing.T) {
	w := &fakeMutationWaiter{err: errors.New("FAILED")}
	msg := awaitMutationCmd(w, mutationCreate, 1, "T", "s", "id", "tok", "/tmp/a1s-create-z.yaml")()
	done := msg.(mutationDoneMsg)
	if done.err == nil {
		t.Error("waiter failure not propagated to mutationDoneMsg")
	}
	if done.sourcePath != "/tmp/a1s-create-z.yaml" {
		t.Errorf("sourcePath not carried to done msg: %q", done.sourcePath)
	}
}

func TestLoadCreateSchemaCmd(t *testing.T) {
	d := &fakeSchemaDescriber{schema: `{"properties":{"A":{}}}`, provisioning: "FULLY_MUTABLE"}
	msg := loadCreateSchemaCmd(d, nil, "AWS::S3::Bucket", "111/us-east-1")()
	loaded, ok := msg.(createSchemaLoadedMsg)
	if !ok {
		t.Fatalf("want createSchemaLoadedMsg, got %T", msg)
	}
	if loaded.schema != `{"properties":{"A":{}}}` || loaded.typeName != "AWS::S3::Bucket" || loaded.scopeKey != "111/us-east-1" {
		t.Errorf("unexpected msg: %+v", loaded)
	}
	if loaded.provisioning != "FULLY_MUTABLE" {
		t.Errorf("provisioning not propagated: %q", loaded.provisioning)
	}
}

func TestLoadCreateSchemaCmd_ErrorIsEmptySchema(t *testing.T) {
	d := &fakeSchemaDescriber{err: errors.New("describe failed")}
	msg := loadCreateSchemaCmd(d, nil, "T", "s")()
	loaded := msg.(createSchemaLoadedMsg)
	if loaded.schema != "" || loaded.provisioning != "" {
		t.Errorf("an unavailable description should yield empty fields, got %+v", loaded)
	}
}

// stubGetter is a fetch.DetailGetter returning a canned current state, for the
// edit-load command tests (the shared fakeGetter has no per-id payload).
type stubGetter struct {
	json string
	err  error
}

func (g stubGetter) GetDetail(ctx context.Context, typeName, id string) (string, error) {
	return g.json, g.err
}

func TestLoadEditCmd_Success(t *testing.T) {
	d := &fakeSchemaDescriber{schema: `{"properties":{"A":{}}}`, provisioning: "IMMUTABLE"}
	g := stubGetter{json: `{"A":"x"}`}
	msg := loadEditCmd(g, d, nil, "AWS::S3::Bucket", "my-id", "111/us-east-1")()
	rdy, ok := msg.(editReadyMsg)
	if !ok {
		t.Fatalf("want editReadyMsg, got %T", msg)
	}
	if rdy.err != nil {
		t.Fatalf("unexpected err: %v", rdy.err)
	}
	if rdy.current != `{"A":"x"}` || rdy.schema != `{"properties":{"A":{}}}` || rdy.provisioning != "IMMUTABLE" {
		t.Errorf("unexpected editReadyMsg: %+v", rdy)
	}
	if rdy.identifier != "my-id" || rdy.typeName != "AWS::S3::Bucket" || rdy.scopeKey != "111/us-east-1" {
		t.Errorf("attribution wrong: %+v", rdy)
	}
}

func TestLoadEditCmd_CurrentStateErrorAbandons(t *testing.T) {
	d := &fakeSchemaDescriber{schema: `{"properties":{"A":{}}}`}
	g := stubGetter{err: errors.New("AccessDenied")}
	msg := loadEditCmd(g, d, nil, "T", "my-id", "s")().(editReadyMsg)
	if msg.err == nil {
		t.Error("a current-state fetch failure must surface as editReadyMsg.err")
	}
}
