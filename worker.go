package main

import (
	"bufio"
	"context"
	wire "encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"time"
)

// The privileged endpoint accepts only a fixed-size index into the root-owned
// configuration. Paths, exclusion rules and output locations never come from
// the web process. SQLite, SVG and HTTP stay outside this worker.
const socketPath = "/run/byteterrain-scan.sock"

type scanMessage struct {
	Entry scanEntry
	Done  *Result
	Error string
}

func worker(c Config, in io.Reader, out io.Writer) error {
	var index uint32
	if err := wire.Read(in, wire.BigEndian, &index); err != nil {
		return err
	}
	if int(index) >= len(c.Targets) {
		return errors.New("invalid scan target")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// EOF on the request socket means the caller canceled or exited.
	go func() { var b [1]byte; in.Read(b[:]); cancel() }()
	buf := bufio.NewWriterSize(out, 64*1024)
	enc := gob.NewEncoder(buf)
	res, err := collect(ctx, c, c.Targets[index], &Progress{}, func(item scanEntry) error {
		return enc.Encode(scanMessage{Entry: item})
	})
	if ctx.Err() != nil {
		return nil
	}
	end := scanMessage{Done: &res}
	if err != nil {
		end.Error = err.Error()
	}
	if err = enc.Encode(end); err != nil {
		return err
	}
	return buf.Flush()
}

func remoteScan(ctx context.Context, c Config, t Target, p *Progress, emit func(scanEntry) error) (Result, error) {
	index := slices.Index(c.Targets, t)
	if index < 0 {
		return Result{}, errors.New("invalid scan target")
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return Result{}, fmt.Errorf("connect to scan worker: %w", err)
	}
	defer conn.Close()
	return receiveScan(ctx, conn, uint32(index), p, emit)
}

func receiveScan(ctx context.Context, conn net.Conn, index uint32, p *Progress, emit func(scanEntry) error) (Result, error) {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := wire.Write(conn, wire.BigEndian, index); err != nil {
		return Result{}, err
	}
	dec := gob.NewDecoder(bufio.NewReaderSize(conn, 64*1024))
	for {
		var msg scanMessage
		if err := dec.Decode(&msg); err != nil {
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			return Result{}, fmt.Errorf("incomplete scan from worker: %w", err)
		}
		if msg.Error != "" {
			return Result{}, errors.New(msg.Error)
		}
		if msg.Done != nil {
			p.Skipped.Store(msg.Done.Skipped)
			if msg.Done.Files != p.Files.Load() || msg.Done.Bytes != p.Bytes.Load() {
				return Result{}, errors.New("inconsistent scan totals")
			}
			return *msg.Done, nil
		}
		if err := emit(msg.Entry); err != nil {
			return Result{}, err
		}
		if !msg.Entry.Folder {
			p.Files.Add(1)
			p.Bytes.Add(msg.Entry.Bytes)
		}
	}
}
