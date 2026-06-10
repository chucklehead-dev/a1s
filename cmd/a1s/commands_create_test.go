package main

import (
	"context"
	"errors"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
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
	msg := mutate.CreateResourceCmd(mut, 7, "AWS::S3::Bucket", "111/us-east-1", `{"BucketName":"b"}`, "/tmp/a1s-create-x.yaml")()
	started, ok := msg.(mutate.MutationStartedMsg)
	if !ok {
		t.Fatalf("want mutate.MutationStartedMsg, got %T", msg)
	}
	if started.Op != mutate.MutationCreate || started.Gen != 7 || started.Token != "tok-1" || started.Identifier != "id-1" {
		t.Errorf("unexpected started msg: %+v", started)
	}
	if started.SourcePath != "/tmp/a1s-create-x.yaml" {
		t.Errorf("sourcePath not echoed: %q", started.SourcePath)
	}
	if mut.gotDesired != `{"BucketName":"b"}` {
		t.Errorf("desired state not forwarded: %q", mut.gotDesired)
	}
}

func TestCreateResourceCmd_Error(t *testing.T) {
	mut := &fakeResourceMutator{createErr: errors.New("AccessDenied")}
	msg := mutate.CreateResourceCmd(mut, 1, "T", "s", "{}", "/tmp/a1s-create-y.yaml")()
	e, ok := msg.(mutate.MutationStartErrMsg)
	if !ok {
		t.Fatalf("want mutate.MutationStartErrMsg, got %T", msg)
	}
	if e.Op != mutate.MutationCreate || e.SourcePath != "/tmp/a1s-create-y.yaml" {
		t.Errorf("unexpected start-err msg: %+v", e)
	}
}

func TestUpdateResourceCmd_Success(t *testing.T) {
	mut := &fakeResourceMutator{updateToken: "tok-u"}
	patch := `[{"op":"replace","path":"/A","value":"y"}]`
	msg := mutate.UpdateResourceCmd(mut, 5, "AWS::S3::Bucket", "111/us-east-1", "my-id", patch, "/tmp/a1s-edit-x.yaml")()
	started, ok := msg.(mutate.MutationStartedMsg)
	if !ok {
		t.Fatalf("want mutate.MutationStartedMsg, got %T", msg)
	}
	if started.Op != mutate.MutationUpdate || started.Gen != 5 || started.Identifier != "my-id" || started.Token != "tok-u" {
		t.Errorf("unexpected started msg: %+v", started)
	}
	if started.SourcePath != "/tmp/a1s-edit-x.yaml" {
		t.Errorf("sourcePath not echoed: %q", started.SourcePath)
	}
	if mut.gotPatch != patch {
		t.Errorf("patch not forwarded: %q", mut.gotPatch)
	}
}

func TestUpdateResourceCmd_Error(t *testing.T) {
	mut := &fakeResourceMutator{updateErr: errors.New("ValidationException")}
	msg := mutate.UpdateResourceCmd(mut, 1, "T", "s", "id", "[]", "/tmp/a1s-edit-y.yaml")()
	e, ok := msg.(mutate.MutationStartErrMsg)
	if !ok {
		t.Fatalf("want mutate.MutationStartErrMsg, got %T", msg)
	}
	if e.Op != mutate.MutationUpdate || e.SourcePath != "/tmp/a1s-edit-y.yaml" {
		t.Errorf("unexpected start-err msg: %+v", e)
	}
}

func TestAwaitMutationCmd_Success(t *testing.T) {
	w := &fakeMutationWaiter{}
	msg := mutate.AwaitMutationCmd(w, mutate.MutationUpdate, 4, "T", "s", "id", "tok", "")()
	done, ok := msg.(mutate.MutationDoneMsg)
	if !ok {
		t.Fatalf("want mutate.MutationDoneMsg, got %T", msg)
	}
	if done.Err != nil || done.Gen != 4 || done.Identifier != "id" || done.Op != mutate.MutationUpdate {
		t.Errorf("unexpected done msg: %+v", done)
	}
	if w.gotToken != "tok" {
		t.Errorf("token not forwarded: %q", w.gotToken)
	}
	if w.gotMax != mutate.WaitTimeout {
		t.Errorf("maxWait = %v, want %v", w.gotMax, mutate.WaitTimeout)
	}
}

func TestAwaitMutationCmd_Failure(t *testing.T) {
	w := &fakeMutationWaiter{err: errors.New("FAILED")}
	msg := mutate.AwaitMutationCmd(w, mutate.MutationCreate, 1, "T", "s", "id", "tok", "/tmp/a1s-create-z.yaml")()
	done := msg.(mutate.MutationDoneMsg)
	if done.Err == nil {
		t.Error("waiter failure not propagated to mutate.MutationDoneMsg")
	}
	if done.SourcePath != "/tmp/a1s-create-z.yaml" {
		t.Errorf("sourcePath not carried to done msg: %q", done.SourcePath)
	}
}

func TestLoadCreateSchemaCmd(t *testing.T) {
	d := &fakeSchemaDescriber{schema: `{"properties":{"A":{}}}`, provisioning: "FULLY_MUTABLE"}
	msg := mutate.LoadCreateSchemaCmd(d, nil, "AWS::S3::Bucket", "111/us-east-1")()
	loaded, ok := msg.(mutate.CreateSchemaLoadedMsg)
	if !ok {
		t.Fatalf("want mutate.CreateSchemaLoadedMsg, got %T", msg)
	}
	if loaded.Schema != `{"properties":{"A":{}}}` || loaded.TypeName != "AWS::S3::Bucket" || loaded.ScopeKey != "111/us-east-1" {
		t.Errorf("unexpected msg: %+v", loaded)
	}
	if loaded.Provisioning != "FULLY_MUTABLE" {
		t.Errorf("provisioning not propagated: %q", loaded.Provisioning)
	}
}

func TestLoadCreateSchemaCmd_ErrorIsEmptySchema(t *testing.T) {
	d := &fakeSchemaDescriber{err: errors.New("describe failed")}
	msg := mutate.LoadCreateSchemaCmd(d, nil, "T", "s")()
	loaded := msg.(mutate.CreateSchemaLoadedMsg)
	if loaded.Schema != "" || loaded.Provisioning != "" {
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
	msg := mutate.LoadEditCmd(g, d, nil, "AWS::S3::Bucket", "my-id", "111/us-east-1")()
	rdy, ok := msg.(mutate.EditReadyMsg)
	if !ok {
		t.Fatalf("want mutate.EditReadyMsg, got %T", msg)
	}
	if rdy.Err != nil {
		t.Fatalf("unexpected err: %v", rdy.Err)
	}
	if rdy.Current != `{"A":"x"}` || rdy.Schema != `{"properties":{"A":{}}}` || rdy.Provisioning != "IMMUTABLE" {
		t.Errorf("unexpected mutate.EditReadyMsg: %+v", rdy)
	}
	if rdy.Identifier != "my-id" || rdy.TypeName != "AWS::S3::Bucket" || rdy.ScopeKey != "111/us-east-1" {
		t.Errorf("attribution wrong: %+v", rdy)
	}
}

func TestLoadEditCmd_CurrentStateErrorAbandons(t *testing.T) {
	d := &fakeSchemaDescriber{schema: `{"properties":{"A":{}}}`}
	g := stubGetter{err: errors.New("AccessDenied")}
	msg := mutate.LoadEditCmd(g, d, nil, "T", "my-id", "s")().(mutate.EditReadyMsg)
	if msg.Err == nil {
		t.Error("a current-state fetch failure must surface as mutate.EditReadyMsg.err")
	}
}
