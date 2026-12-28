package logs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
)

func keepAll(e logs.Entry) (logs.Entry, bool) { return e, true }

func messages(entries []logs.Entry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Message)
	}
	return out
}

func TestLiveCursorContinuesWithoutGap(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 0, 0)
	const app = "app-1"

	start, err := mgr.ReadSince(app, "", 10)
	if err != nil || start.Gap || len(start.Entries) != 0 || start.Next == "" {
		t.Fatalf("empty start = %+v, %v", start, err)
	}
	for i := range 5 {
		mgr.Append(app, "stdout", fmt.Sprintf("line-%d", i), "")
	}
	first, err := mgr.ReadSince(app, start.Next, 3)
	if err != nil || first.Gap || strings.Join(messages(first.Entries), ",") != "line-0,line-1,line-2" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	second, err := mgr.ReadSince(app, first.Next, 3)
	if err != nil || second.Gap || strings.Join(messages(second.Entries), ",") != "line-3,line-4" {
		t.Fatalf("second page = %+v, %v", second, err)
	}
	if second.Entries[0].Seq != first.Entries[2].Seq+1 {
		t.Fatalf("Seq is not contiguous: %d then %d", first.Entries[2].Seq, second.Entries[0].Seq)
	}
}

func TestLiveCursorGaps(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mgr := logs.NewManager(dir, 0, 0)
	const app = "app-1"
	origin := mgr.CursorAt(app, 0)
	for i := range logs.LiveBufferEntries + 50 {
		mgr.Append(app, "stdout", fmt.Sprintf("line-%d", i), "")
	}

	evicted, err := mgr.ReadSince(app, origin, 1)
	if err != nil || !evicted.Gap || evicted.Entries[0].Message != "line-50" {
		t.Fatalf("evicted cursor = %+v, %v", evicted, err)
	}
	if edge, err := mgr.ReadSince(app, mgr.CursorAt(app, 50), 1); err != nil || edge.Gap || edge.Entries[0].Message != "line-50" {
		t.Fatalf("cursor right before the oldest entry must not report a gap: %+v, %v", edge, err)
	}
	if future, err := mgr.ReadSince(app, mgr.CursorAt(app, 1<<40), 1); err != nil || !future.Gap || future.Entries[0].Message != "line-50" {
		t.Fatalf("future cursor = %+v, %v", future, err)
	}
	if other, err := mgr.ReadSince(app, mgr.CursorAt("app-2", 60), 1); err != nil || !other.Gap {
		t.Fatalf("cursor of another app = %+v, %v", other, err)
	}

	// A new Manager over the same directory is what a daemon restart looks like.
	restarted := logs.NewManager(dir, 0, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	begin := time.Now()
	batch, err := restarted.WaitSince(ctx, app, evicted.Next, 10)
	if err != nil || !batch.Gap || len(batch.Entries) != 0 {
		t.Fatalf("cursor from a previous boot = %+v, %v", batch, err)
	}
	if time.Since(begin) > time.Second {
		t.Fatal("a cursor from a previous boot must not wait")
	}
}

func TestLiveCursorRejectsMalformedInput(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 0, 0)
	valid := mgr.CursorAt("app-1", 1)
	for _, bad := range []string{"x", "not base64!", valid[:len(valid)-4], valid + "AAAA", "_" + valid[1:], strings.Repeat("A", 4096)} {
		if _, err := mgr.ReadSince("app-1", bad, 1); !errors.Is(err, logs.ErrInvalidCursor) {
			t.Errorf("cursor %.40q: err = %v, want ErrInvalidCursor", bad, err)
		}
	}
}

// Many writers and one waiting follower: every entry arrives exactly once and in Seq order.
func TestLiveConcurrentWritersLoseNothing(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 0, 0)
	const app, writers, each = "app-1", 8, 200
	cursor := mgr.CursorAt(app, 0)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	type result struct {
		seen []logs.Entry
		err  error
	}
	results := make(chan result, 3)
	for range 3 {
		go func() {
			var r result
			next := cursor
			for len(r.seen) < writers*each {
				batch, err := mgr.WaitSince(ctx, app, next, 7)
				if err != nil {
					r.err = err
					break
				}
				if batch.Gap {
					r.err = errors.New("unexpected gap")
					break
				}
				r.seen = append(r.seen, batch.Entries...)
				next = batch.Next
			}
			results <- r
		}()
	}

	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range each {
				mgr.Append(app, "stdout", fmt.Sprintf("%d/%d", w, i), "")
			}
		})
	}
	wg.Wait()

	disk, err := mgr.Tail(app, writers*each)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		r := <-results
		if r.err != nil {
			t.Fatalf("follower: %v after %d entries", r.err, len(r.seen))
		}
		for i, e := range r.seen {
			if e.Seq != uint64(i+1) {
				t.Fatalf("entry %d has Seq %d", i, e.Seq)
			}
			if e.Message != disk[i].Message {
				t.Fatalf("entry %d: buffer has %q, file has %q", i, e.Message, disk[i].Message)
			}
		}
	}
}

// Reading the file while the app writes and then following must neither skip nor repeat entries.
func TestTailWithCursorIsExactUnderConcurrentWrites(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 0, 0)
	const app, total = "app-1", 1500
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range total {
			mgr.Append(app, "stdout", fmt.Sprint(i), "")
		}
	}()
	for range 20 {
		tail, cursor, err := mgr.TailWithCursor(context.Background(), app, total, keepAll)
		if err != nil {
			t.Fatal(err)
		}
		if len(tail) == total {
			break
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		batch, err := mgr.WaitSince(ctx, app, cursor, 1)
		cancel()
		if err != nil || batch.Gap {
			t.Fatalf("follow after tail: %+v, %v", batch, err)
		}
		if got, want := batch.Entries[0].Message, fmt.Sprint(len(tail)); got != want {
			t.Fatalf("after a tail of %d entries, follow started at %s", len(tail), got)
		}
	}
	<-done
}

func TestReleasedLiveBufferReportsGapAndWakesWaiters(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 0, 0)
	mgr.Append("gone", "stdout", "old-1", "")
	mgr.Append("gone", "stdout", "old-2", "")
	mgr.Append("kept", "stdout", "kept-1", "")
	old := mgr.CursorAt("gone", 1)
	keptStart := mgr.CursorAt("kept", 0)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got := make(chan logs.LiveBatch, 1)
	go func() {
		batch, _ := mgr.WaitSince(ctx, "gone", mgr.CursorAt("gone", 2), 5)
		got <- batch
	}()
	time.Sleep(20 * time.Millisecond)
	mgr.ReleaseLiveExcept(func(id string) bool { return id == "kept" })
	mgr.Append("gone", "stdout", "new-1", "")

	if batch := <-got; strings.Join(messages(batch.Entries), ",") != "new-1" {
		t.Fatalf("waiter got %+v", batch)
	}
	if batch, err := mgr.ReadSince("gone", old, 5); err != nil || !batch.Gap {
		t.Fatalf("old cursor after release = %+v, %v; want a gap", batch, err)
	}
	if batch, err := mgr.ReadSince("kept", keptStart, 5); err != nil || batch.Gap || len(batch.Entries) != 1 {
		t.Fatalf("kept app = %+v, %v", batch, err)
	}
}

func TestSeqStaysOutOfFilesAndJSON(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 0, 0)
	ch, cancel := mgr.Subscribe("app-1")
	defer cancel()
	mgr.Append("app-1", "stdout", "hello", "")
	entry := <-ch
	if entry.Seq != 1 {
		t.Fatalf("live Seq = %d", entry.Seq)
	}
	encoded, _ := json.Marshal(entry)
	disk, err := os.ReadFile(mgr.AppLogPath("app-1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{encoded, disk} {
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 3 {
			t.Fatalf("entry must keep exactly timestamp, stream and message: %s (%v)", raw, err)
		}
	}
}

func TestTailWithCursorSurvivesOversizedAndBrokenLines(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 0, 0)
	mgr.Append("app-1", "stdout", "before", "")
	mgr.Append("app-1", "stdout", strings.Repeat("x", 3<<20), "")
	f, err := os.OpenFile(mgr.AppLogPath("app-1"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("not json\n")
	_ = f.Close()
	mgr.Append("app-1", "stderr", "after", "")

	got, _, err := mgr.TailWithCursor(context.Background(), "app-1", 3, keepAll)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %d entries, %v", len(got), err)
	}
	if !strings.HasPrefix(got[0].Message, "[line omitted") || got[1].Message != "not json" || got[2].Message != "after" {
		t.Fatalf("unexpected tail: %q", messages(got))
	}
}

// An agent reading a log must not stop its rotation (Windows refuses to rename open files).
func TestTailDoesNotBlockRotation(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 200, 2)
	mgr.Append("app-1", "stdout", "first", "")
	_, _, err := mgr.TailWithCursor(context.Background(), "app-1", 10, func(e logs.Entry) (logs.Entry, bool) {
		for range 5 { // the file is open here
			mgr.Append("app-1", "stdout", strings.Repeat("y", 80), "")
		}
		return e, true
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mgr.AppLogPath("app-1") + ".1"); err != nil {
		t.Fatalf("log did not rotate while it was being read: %v", err)
	}
}
