package main

import (
	"context"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
)

func seedGateRun(t *testing.T, dir, status, reportJSON string) {
	t.Helper()
	st, err := store.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	if err := st.Put(ctx, store.Run{ID: "run-gate", Status: status, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutArtifact(ctx, "run-gate", "ginkgo.json", []byte(reportJSON)); err != nil {
		t.Fatal(err)
	}
}

func TestRunGateExitCodes(t *testing.T) {
	dir := t.TempDir()
	seedGateRun(t, dir, "failed", `{"suiteDescription":"S","suiteSucceeded":false,"specReports":[
		{"leafNodeText":"A","state":"passed"},
		{"leafNodeText":"B","state":"failed"}]}`)

	if code := runGate([]string{"--store", dir, "--min-pass-rate", "0.9"}); code != 3 {
		t.Errorf("violating gate exit = %d, want 3", code)
	}
	if code := runGate([]string{"--store", dir, "--min-pass-rate", "0.4", "--require-pass=false"}); code != 0 {
		t.Errorf("met gate exit = %d, want 0", code)
	}
	if code := runGate([]string{"--store", dir, "--min-pass-rate", "2"}); code != 2 {
		t.Errorf("bad rate exit = %d, want 2", code)
	}
}

func TestRunGateNeedsAReport(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.Put(context.Background(), store.Run{ID: "run-empty", Status: "error", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if code := runGate([]string{"--store", dir}); code != 1 {
		t.Errorf("missing report exit = %d, want 1", code)
	}
}
