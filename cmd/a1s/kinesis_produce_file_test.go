package main

// Feature (e): produce a Kinesis record from a picked local file (U). The file
// body reaches the producer, gated by read-only, capped by the record-size
// limit, and routed through the existing partition-key prompt.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeKinesisClient records PutRecord payloads; the lister/iterator/reader
// methods are unused by these tests.
type fakeKinesisClient struct {
	puts [][]byte
	keys []string
}

func (f *fakeKinesisClient) ListShards(context.Context, string) ([]awsclient.KinesisShard, error) {
	return nil, nil
}
func (f *fakeKinesisClient) GetShardIterator(context.Context, string, string, awsclient.KinesisIteratorType, string, time.Time) (string, error) {
	return "", nil
}
func (f *fakeKinesisClient) GetRecords(context.Context, string, int) (awsclient.KinesisRecordsPage, error) {
	return awsclient.KinesisRecordsPage{}, nil
}
func (f *fakeKinesisClient) PutRecord(_ context.Context, _, partitionKey string, data []byte) error {
	f.puts = append(f.puts, data)
	f.keys = append(f.keys, partitionKey)
	return nil
}

// paneWithKinesis parks a model on the event-stream pane over a Kinesis source.
func paneWithKinesis(t *testing.T, client awsclient.KinesisClient) model {
	t.Helper()
	m := withSession(newTestModel(t))
	m.overlay = overlayEventStream
	m.streams.Pane = streams.NewPaneScreen()
	m.streams.Pane.Kind = streams.KindKinesis
	m.streams.Pane.Source = &streams.KinesisSource{Client: client, StreamName: "my-stream", Shards: []string{"shard-0"}}
	return m
}

func TestKinesisProduceFromFileReachesProducer(t *testing.T) {
	client := &fakeKinesisClient{}
	m := paneWithKinesis(t, client)

	dir := t.TempDir()
	path := filepath.Join(dir, "rec.json")
	if err := os.WriteFile(path, []byte(`{"hello":"world"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if cmd := m.produceKinesisFromFile(path); cmd == nil {
		t.Fatal("produceKinesisFromFile should arm the partition-key prompt")
	}
	if m.kinesisProduce.phase != "prompt" {
		t.Fatalf("expected the partition-key prompt phase, got %q", m.kinesisProduce.phase)
	}

	// Drive the partition-key prompt: type a key and submit.
	for _, r := range "pk-1" {
		m.handleKinesisProducePromptKey(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	cmd := m.handleKinesisProducePromptKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainCmd(cmd)

	if len(client.puts) != 1 || string(client.puts[0]) != `{"hello":"world"}` {
		t.Fatalf("file body did not reach the producer: %v", client.puts)
	}
	if len(client.keys) != 1 || client.keys[0] != "pk-1" {
		t.Fatalf("partition key not threaded: %v", client.keys)
	}
}

func TestKinesisProduceFromFileReadOnlyGate(t *testing.T) {
	client := &fakeKinesisClient{}
	m := paneWithKinesis(t, client)
	m.readOnly = true

	// The U interception applies the read-only gate before opening the picker;
	// drive that path through the adapter.
	streamsPaneAdapter{&m}.update(&m, tea.KeyPressMsg{Code: 'U', Text: "U"})
	if m.overlay == overlayFilePicker {
		t.Error("read-only mode must not open the produce-from-file picker")
	}
	if m.kinesisProduce.phase == "prompt" {
		t.Error("read-only mode must not arm the produce prompt")
	}
}

func TestKinesisProduceFromFileRejectsOversize(t *testing.T) {
	client := &fakeKinesisClient{}
	m := paneWithKinesis(t, client)

	dir := t.TempDir()
	path := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(path, make([]byte, MaxKinesisRecordBytes+1), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	m.produceKinesisFromFile(path)
	if m.kinesisProduce.phase == "prompt" {
		t.Error("oversize file must not arm the produce prompt")
	}
	if len(client.puts) != 0 {
		t.Errorf("oversize file must not produce: %v", client.puts)
	}
}

// drainCmd runs a tea.Cmd and its batched children synchronously.
func drainCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			drainCmd(c)
		}
	}
}
