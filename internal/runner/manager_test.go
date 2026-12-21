package runner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"ansambl/internal/discovery"
)

func TestManagerRunDemoPlaybookAndReplay(t *testing.T) {
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("ansible-playbook not installed")
	}

	demoDir := filepath.Join("..", "..", "examples", "demo-repo")
	svc := discovery.NewService(demoDir, nil)
	snap, err := svc.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover(demo-repo): %v", err)
	}

	mgr := NewManager(demoDir)
	finishedCh := make(chan RunSummary, 1)
	mgr.SetOnFinish(func(s RunSummary) {
		finishedCh <- s
	})

	// Dangerous playbook without confirmation must be rejected.
	_, err = mgr.Start(RunRequest{
		Kind:     "playbook",
		Playbook: "playbooks/maintenance.yml",
		Check:    false,
	}, snap)
	if !errors.Is(err, ErrDangerousUnconfirmed) {
		t.Fatalf("expected ErrDangerousUnconfirmed, got %v", err)
	}

	// Run site.yml in check mode against webservers.
	summary, err := mgr.Start(RunRequest{
		Kind:     "playbook",
		Playbook: "playbooks/site.yml",
		Limit:    "webservers",
		Tags:     []string{"config"},
		Check:    true,
	}, snap)
	if err != nil {
		t.Fatalf("Start(site.yml): %v", err)
	}
	if summary.Status != "running" {
		t.Fatalf("initial status = %q, want running", summary.Status)
	}

	// Subscribe immediately and collect events until channel closes.
	backlog, _, terminal, ch, cancel, err := mgr.Subscribe(summary.ID, 0)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer cancel()

	lineCount := len(backlog)
	sawStatus := terminal != nil
	if ch != nil {
		for evt := range ch {
			if evt.Type == "line" {
				lineCount++
			}
			if evt.Type == "status" {
				sawStatus = true
			}
		}
	}

	var finalSummary RunSummary
	select {
	case finalSummary = <-finishedCh:
	case <-time.After(15 * time.Second):
		t.Fatalf("timed out waiting for playbook completion")
	}

	if !sawStatus {
		t.Fatalf("expected status event on SSE subscription")
	}
	if lineCount == 0 {
		t.Fatalf("expected captured log lines, got 0")
	}
	if finalSummary.Status != "succeeded" {
		t.Fatalf("final status = %q, want succeeded", finalSummary.Status)
	}
	if finalSummary.Recap == nil || finalSummary.Recap.Totals.OK < 2 {
		t.Fatalf("expected PLAY RECAP with ok>=2, got %+v", finalSummary.Recap)
	}

	// Replay with afterSeq=2 must return only lines with seq > 2 plus terminal status.
	replayLines, replayRecap, replayTerminal, replayCh, replayCancel, err := mgr.Subscribe(summary.ID, 2)
	if err != nil {
		t.Fatalf("replay Subscribe: %v", err)
	}
	defer replayCancel()
	if replayCh != nil {
		t.Fatalf("expected nil live channel for finished run")
	}
	if replayTerminal == nil || replayTerminal.Status != "succeeded" {
		t.Fatalf("expected terminal status on replay, got %+v", replayTerminal)
	}
	if replayRecap == nil || len(replayRecap.Hosts) != 2 {
		t.Fatalf("expected replay recap for 2 hosts, got %+v", replayRecap)
	}
	for _, l := range replayLines {
		if l.Seq <= 2 {
			t.Fatalf("replay included seq=%d <= 2", l.Seq)
		}
	}
}

func TestManagerStopAndBusyConflict(t *testing.T) {
	if _, err := exec.LookPath("just"); err != nil {
		t.Skip("just not installed")
	}

	dir := t.TempDir()
	justfile := "hold:\n\t@echo ready\n\t@sleep 10\n"
	if err := writeTestFile(filepath.Join(dir, "justfile"), justfile); err != nil {
		t.Fatal(err)
	}

	snap := &discovery.Snapshot{
		JustRecipes: []discovery.JustRecipe{{Name: "hold"}},
	}

	mgr := NewManager(dir)
	finishedCh := make(chan RunSummary, 1)
	mgr.SetOnFinish(func(s RunSummary) {
		finishedCh <- s
	})

	run1, err := mgr.Start(RunRequest{Kind: "just", Recipe: "hold"}, snap)
	if err != nil {
		t.Fatalf("Start(hold): %v", err)
	}

	// Second concurrent run must fail with ErrBusy.
	if _, err := mgr.Start(RunRequest{Kind: "just", Recipe: "hold"}, snap); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy for concurrent run, got %v", err)
	}

	// Give the child a moment to enter sleep, then send SIGINT.
	time.Sleep(150 * time.Millisecond)
	if _, err := mgr.Stop(run1.ID, false); err != nil {
		t.Fatalf("Stop(SIGINT): %v", err)
	}

	select {
	case finalSummary := <-finishedCh:
		if finalSummary.Status != "stopped" {
			t.Fatalf("final status = %q, want stopped", finalSummary.Status)
		}
	case <-time.After(5 * time.Second):
		mgr.Shutdown(context.Background())
		t.Fatalf("timed out waiting for stopped run")
	}

	if mgr.Active() != nil {
		t.Fatalf("expected Active() == nil after stop")
	}
}

func writeTestFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}
