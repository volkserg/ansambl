package runner

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"ansambl/internal/ansi"
	"ansambl/internal/discovery"
)

const (
	maxBufferedRuns = 10
	maxLinesPerRun  = 20000
	subChannelSize  = 256
)

var (
	ErrBusy                 = errors.New("another run is already in progress")
	ErrDangerousUnconfirmed = errors.New("dangerous target requires explicit confirmation when --check is disabled")
	ErrNotFound             = errors.New("run not found")
	ErrNotRunning           = errors.New("run is not active")
)

// RunSummary describes metadata and final status of a command execution.
type RunSummary struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Target     string     `json:"target"`
	Command    string     `json:"command"`
	Argv       []string   `json:"argv"`
	Request    RunRequest `json:"request"`
	Status     string     `json:"status"` // "running" | "succeeded" | "failed" | "stopped"
	ExitCode   *int       `json:"exit_code,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	DurationMs int64      `json:"duration_ms"`
	Dangerous  bool       `json:"dangerous"`
	Recap      *Recap     `json:"recap,omitempty"`
	HasLiveLog bool       `json:"has_live_log"`
}

// LogLine is a single parsed output line emitted over SSE and stored in memory.
type LogLine struct {
	Seq   int64       `json:"seq"`
	TS    time.Time   `json:"ts"`
	Spans []ansi.Span `json:"spans"`
}

// StatusPayload is the SSE payload emitted on run completion.
type StatusPayload struct {
	Status     string    `json:"status"`
	ExitCode   int       `json:"exit_code"`
	DurationMs int64     `json:"duration_ms"`
	FinishedAt time.Time `json:"finished_at"`
	Recap      *Recap    `json:"recap,omitempty"`
}

// Event is pushed to SSE subscribers while a run is active.
type Event struct {
	Type    string // "line" | "recap" | "status"
	ID      int64  // non-zero for "line"
	Payload any
}

type runRecord struct {
	mu            sync.Mutex
	summary       RunSummary
	lines         []LogLine
	nextSeq       int64
	pgid          int
	stopRequested bool
	finished      bool
	done          chan struct{}
	subs          map[int]chan Event
	nextSubID     int
}

// Manager coordinates active execution, in-memory run buffers, and SSE subscriptions.
type Manager struct {
	repoDir string

	mu       sync.RWMutex
	activeID string
	runs     map[string]*runRecord
	order    []string
	onFinish func(RunSummary)
}

// NewManager creates a runner Manager scoped to repoDir.
func NewManager(repoDir string) *Manager {
	return &Manager{
		repoDir: repoDir,
		runs:    make(map[string]*runRecord),
	}
}

// SetOnFinish registers a callback invoked once whenever a run terminates.
func (m *Manager) SetOnFinish(fn func(RunSummary)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onFinish = fn
}

// Start validates req against snap, spawns the process in its own process group,
// and begins streaming output to subscribers.
func (m *Manager) Start(req RunRequest, snap *discovery.Snapshot) (RunSummary, error) {
	preview, err := BuildPreview(req, snap)
	if err != nil {
		return RunSummary{}, err
	}
	if preview.RequiresConfirmation && !req.ConfirmDangerous {
		return RunSummary{}, ErrDangerousUnconfirmed
	}

	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = "playbook"
	}
	target := req.Playbook
	if kind == "just" {
		target = req.Recipe
	}

	now := time.Now().UTC()
	reqCopy := sanitizeStoredRequest(req, kind)

	rec := &runRecord{
		summary: RunSummary{
			ID:         generateRunID(now),
			Kind:       kind,
			Target:     target,
			Command:    preview.Command,
			Argv:       append([]string{}, preview.Argv...),
			Request:    reqCopy,
			Status:     "running",
			StartedAt:  now,
			Dangerous:  preview.Dangerous,
			HasLiveLog: true,
		},
		lines: make([]LogLine, 0, 128),
		done:  make(chan struct{}),
		subs:  make(map[int]chan Event),
	}

	m.mu.Lock()
	if m.activeID != "" {
		m.mu.Unlock()
		return RunSummary{}, ErrBusy
	}
	m.activeID = rec.summary.ID
	m.runs[rec.summary.ID] = rec
	m.order = append(m.order, rec.summary.ID)
	m.evictOldLocked()
	m.mu.Unlock()

	cmd, pipeReader, pipeWriter, err := m.prepareCommand(preview.Argv)
	if err != nil {
		m.abortUnstarted(rec)
		return RunSummary{}, err
	}

	if err := cmd.Start(); err != nil {
		_ = pipeReader.Close()
		_ = pipeWriter.Close()
		m.abortUnstarted(rec)
		return RunSummary{}, fmt.Errorf("start %s: %w", preview.Argv[0], err)
	}
	_ = pipeWriter.Close()

	rec.mu.Lock()
	rec.pgid = cmd.Process.Pid
	summary := rec.snapshotSummaryLocked()
	rec.mu.Unlock()

	go m.streamAndWait(rec, cmd, pipeReader)

	return summary, nil
}

// Active returns the currently running RunSummary, or nil if idle.
func (m *Manager) Active() *RunSummary {
	m.mu.RLock()
	activeID := m.activeID
	rec := m.runs[activeID]
	m.mu.RUnlock()

	if rec == nil {
		return nil
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	s := rec.snapshotSummaryLocked()
	return &s
}

// Get returns a buffered run's summary and parsed log lines.
func (m *Manager) Get(id string) (RunSummary, []LogLine, bool) {
	m.mu.RLock()
	rec := m.runs[id]
	m.mu.RUnlock()
	if rec == nil {
		return RunSummary{}, nil, false
	}

	rec.mu.Lock()
	defer rec.mu.Unlock()
	lines := make([]LogLine, len(rec.lines))
	copy(lines, rec.lines)
	return rec.snapshotSummaryLocked(), lines, true
}

// HasLiveLog reports whether id currently exists in the in-memory run ring buffer.
func (m *Manager) HasLiveLog(id string) bool {
	m.mu.RLock()
	_, ok := m.runs[id]
	m.mu.RUnlock()
	return ok
}

// Stop sends SIGINT (or SIGKILL when force=true) to the active run's process group.
func (m *Manager) Stop(id string, force bool) (RunSummary, error) {
	m.mu.RLock()
	rec := m.runs[id]
	m.mu.RUnlock()
	if rec == nil {
		return RunSummary{}, ErrNotFound
	}

	rec.mu.Lock()
	if rec.finished || rec.pgid <= 0 {
		rec.mu.Unlock()
		return RunSummary{}, ErrNotRunning
	}
	rec.stopRequested = true
	pgid := rec.pgid
	summary := rec.snapshotSummaryLocked()
	rec.mu.Unlock()

	sig := syscall.SIGINT
	if force {
		sig = syscall.SIGKILL
	}
	if err := syscall.Kill(-pgid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return summary, fmt.Errorf("signal process group %d: %w", pgid, err)
	}
	return summary, nil
}

// Shutdown gracefully interrupts any active child process group and escalates to SIGKILL on timeout.
func (m *Manager) Shutdown(ctx context.Context) {
	m.mu.RLock()
	activeID := m.activeID
	rec := m.runs[activeID]
	m.mu.RUnlock()
	if rec == nil {
		return
	}

	_, _ = m.Stop(activeID, false)

	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()

	select {
	case <-rec.done:
		return
	case <-timer.C:
	case <-ctx.Done():
	}

	_, _ = m.Stop(activeID, true)
	select {
	case <-rec.done:
	case <-time.After(1 * time.Second):
	}
}

// Subscribe atomically retrieves lines after afterSeq and registers for live SSE events.
func (m *Manager) Subscribe(id string, afterSeq int64) (
	backlog []LogLine,
	recap *Recap,
	terminal *StatusPayload,
	ch <-chan Event,
	cancel func(),
	err error,
) {
	m.mu.RLock()
	rec := m.runs[id]
	m.mu.RUnlock()
	if rec == nil {
		return nil, nil, nil, nil, nil, ErrNotFound
	}

	rec.mu.Lock()
	defer rec.mu.Unlock()

	for _, line := range rec.lines {
		if line.Seq > afterSeq {
			backlog = append(backlog, line)
		}
	}
	if rec.summary.Recap != nil {
		recap = cloneRecap(rec.summary.Recap)
	}

	if rec.finished {
		exitCode := 0
		if rec.summary.ExitCode != nil {
			exitCode = *rec.summary.ExitCode
		}
		finishedAt := rec.summary.StartedAt
		if rec.summary.FinishedAt != nil {
			finishedAt = *rec.summary.FinishedAt
		}
		terminal = &StatusPayload{
			Status:     rec.summary.Status,
			ExitCode:   exitCode,
			DurationMs: rec.summary.DurationMs,
			FinishedAt: finishedAt,
			Recap:      recap,
		}
		return backlog, recap, terminal, nil, func() {}, nil
	}

	subID := rec.nextSubID
	rec.nextSubID++
	subCh := make(chan Event, subChannelSize)
	rec.subs[subID] = subCh

	cancelFn := func() {
		rec.mu.Lock()
		if existing, ok := rec.subs[subID]; ok {
			delete(rec.subs, subID)
			close(existing)
		}
		rec.mu.Unlock()
	}

	return backlog, recap, nil, subCh, cancelFn, nil
}

func (m *Manager) prepareCommand(argv []string) (*exec.Cmd, *os.File, *os.File, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create output pipe: %w", err)
	}
	cmd := exec.CommandContext(context.Background(), argv[0], argv[1:]...)
	cmd.Dir = m.repoDir
	cmd.Env = append(os.Environ(),
		"ANSIBLE_FORCE_COLOR=1",
		"PYTHONUNBUFFERED=1",
	)
	cmd.Stdout = pw
	cmd.Stderr = pw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, pr, pw, nil
}

func (m *Manager) abortUnstarted(rec *runRecord) {
	m.mu.Lock()
	if m.activeID == rec.summary.ID {
		m.activeID = ""
	}
	delete(m.runs, rec.summary.ID)
	for i, id := range m.order {
		if id == rec.summary.ID {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	close(rec.done)
}

func (m *Manager) streamAndWait(rec *runRecord, cmd *exec.Cmd, pr *os.File) {
	defer pr.Close()

	ansiParser := ansi.NewParser()
	recapParser := NewRecapParser()
	reader := bufio.NewReaderSize(pr, 32*1024)

	for {
		rawLine, readErr := reader.ReadString('\n')
		if len(rawLine) > 0 {
			cleanRaw := strings.TrimSuffix(rawLine, "\n")
			spans := ansiParser.Parse(cleanRaw)
			plain := ansi.Strip(cleanRaw)
			recapUpdated := recapParser.Feed(plain)
			var recapSnap *Recap
			if recapUpdated {
				recapSnap = recapParser.Snapshot()
			}
			rec.appendLine(spans, recapSnap)
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				rec.appendLine([]ansi.Span{{Text: fmt.Sprintf("[ansambl] output read error: %v", readErr), Cls: "ansi-fg-1"}}, nil)
			}
			break
		}
	}

	waitErr := cmd.Wait()
	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	finishedAt := time.Now().UTC()
	finalRecap := recapParser.Snapshot()

	rec.mu.Lock()
	durationMs := finishedAt.Sub(rec.summary.StartedAt).Milliseconds()
	if durationMs < 0 {
		durationMs = 0
	}
	status := "succeeded"
	if rec.stopRequested {
		status = "stopped"
	} else if waitErr != nil {
		status = "failed"
	}
	rec.summary.Status = status
	rec.summary.ExitCode = &exitCode
	rec.summary.FinishedAt = &finishedAt
	rec.summary.DurationMs = durationMs
	if finalRecap != nil {
		rec.summary.Recap = finalRecap
	}
	rec.finished = true

	statusEvt := Event{
		Type: "status",
		Payload: StatusPayload{
			Status:     status,
			ExitCode:   exitCode,
			DurationMs: durationMs,
			FinishedAt: finishedAt,
			Recap:      cloneRecap(rec.summary.Recap),
		},
	}
	for id, subCh := range rec.subs {
		select {
		case subCh <- statusEvt:
		default:
		}
		close(subCh)
		delete(rec.subs, id)
	}
	finalSummary := rec.snapshotSummaryLocked()
	rec.mu.Unlock()

	m.mu.Lock()
	if m.activeID == rec.summary.ID {
		m.activeID = ""
	}
	m.evictOldLocked()
	onFinish := m.onFinish
	m.mu.Unlock()

	close(rec.done)

	if onFinish != nil {
		onFinish(finalSummary)
	}
}

func (rec *runRecord) appendLine(spans []ansi.Span, recap *Recap) {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	rec.nextSeq++
	line := LogLine{
		Seq:   rec.nextSeq,
		TS:    time.Now().UTC(),
		Spans: spans,
	}
	rec.lines = append(rec.lines, line)
	if len(rec.lines) > maxLinesPerRun {
		rec.lines = rec.lines[len(rec.lines)-maxLinesPerRun:]
	}

	lineEvt := Event{Type: "line", ID: line.Seq, Payload: line}
	rec.broadcastLocked(lineEvt)

	if recap != nil {
		rec.summary.Recap = recap
		rec.broadcastLocked(Event{Type: "recap", Payload: cloneRecap(recap)})
	}
}

func (rec *runRecord) broadcastLocked(evt Event) {
	for _, subCh := range rec.subs {
		select {
		case subCh <- evt:
		default:
			// Slow subscriber; drop non-blocking so runner never stalls.
		}
	}
}

func (rec *runRecord) snapshotSummaryLocked() RunSummary {
	s := rec.summary
	s.Argv = append([]string{}, s.Argv...)
	if s.Status == "running" {
		s.DurationMs = time.Since(s.StartedAt).Milliseconds()
		if s.DurationMs < 0 {
			s.DurationMs = 0
		}
	}
	if s.Recap != nil {
		s.Recap = cloneRecap(s.Recap)
	}
	return s
}

func (m *Manager) evictOldLocked() {
	for len(m.order) > maxBufferedRuns {
		oldestID := m.order[0]
		if oldestID == m.activeID {
			if len(m.order) == 1 {
				return
			}
			oldestID = m.order[1]
			m.order = append(m.order[:1], m.order[2:]...)
		} else {
			m.order = m.order[1:]
		}
		delete(m.runs, oldestID)
	}
}

func cloneRecap(r *Recap) *Recap {
	if r == nil {
		return nil
	}
	hosts := make([]RecapHost, len(r.Hosts))
	copy(hosts, r.Hosts)
	return &Recap{
		Hosts:  hosts,
		Totals: r.Totals,
	}
}

func sanitizeStoredRequest(req RunRequest, kind string) RunRequest {
	req.Kind = kind
	req.ConfirmDangerous = false
	return req
}

func generateRunID(now time.Time) string {
	var raw [4]byte
	_, _ = rand.Read(raw[:])
	return fmt.Sprintf("%s-%s", now.Format("20060102T150405Z"), hex.EncodeToString(raw[:]))
}
