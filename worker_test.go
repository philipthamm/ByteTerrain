package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkerStream(t *testing.T) {
	c, target := fixture(t)
	c.Targets = []Target{target}
	dir := filepath.Join(target.Path, "private")
	must(t, os.Mkdir(dir, 0700))
	file := filepath.Join(dir, "sample.txt")
	must(t, os.WriteFile(file, []byte("private file contents"), 0600))
	must(t, os.Symlink(file, file+".link"))
	must(t, os.Link(file, file+".hardlink"))
	must(t, os.WriteFile(file+".tmp", []byte("excluded"), 0600))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, index := range []uint32{0, 1} {
		client, server := net.Pipe()
		done := make(chan error, 1)
		go func() { defer server.Close(); done <- worker(c, server, server) }()
		var entries []scanEntry
		p := &Progress{}
		r, e := receiveScan(ctx, client, index, p, func(item scanEntry) error { entries = append(entries, item); return nil })
		client.Close()
		workerErr := <-done
		if index == 1 {
			if e == nil || workerErr == nil || len(entries) != 0 {
				t.Fatal("unconfigured target accepted")
			}
			continue
		}
		must(t, e)
		must(t, workerErr)
		if r.Files != 1 || r.Bytes == 0 || r.Skipped != 0 || len(entries) != 2 || entries[0].Parent != entries[1].ID || !entries[1].Folder || entries[1].Bytes != r.Bytes {
			t.Fatal(entries, r)
		}
	}
}

func TestWorkerCancellation(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	go func() { var request [4]byte; server.Read(request[:]); cancel() }()
	_, err := receiveScan(ctx, client, 0, &Progress{}, func(scanEntry) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
