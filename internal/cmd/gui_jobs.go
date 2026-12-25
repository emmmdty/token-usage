package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
)

const (
	guiMaxJobs          = 30
	guiJobRetention     = time.Hour
	guiJobOutputMaxByte = 32 << 10
)

// guiJob is one in-memory asynchronous operation (Codex/agy login/eval).
type guiJob struct {
	id         string
	kind       string
	state      string // running | succeeded | failed | canceled
	message    string
	output     *guiJobOutput
	result     any
	createdAt  time.Time
	finishedAt time.Time
	cancel     context.CancelFunc
	done       chan struct{}
	inputMu    sync.Mutex
	input      *os.File
}

type guiJobView struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	State      string   `json:"state"`
	Message    string   `json:"message"`
	Output     []string `json:"output"`
	Result     any      `json:"result"`
	CreatedAt  string   `json:"created_at"`
	FinishedAt string   `json:"finished_at"`
}

func (j *guiJob) view() guiJobView {
	v := guiJobView{
		ID:        j.id,
		Kind:      j.kind,
		State:     j.state,
		Message:   display.SanitizeControl(j.message),
		Output:    j.output.Lines(),
		Result:    j.result,
		CreatedAt: j.createdAt.UTC().Format(time.RFC3339),
	}
	if !j.finishedAt.IsZero() {
		v.FinishedAt = j.finishedAt.UTC().Format(time.RFC3339)
	}
	return v
}

// guiJobOutput is a thread-safe, bounded line buffer used to capture
// subprocess output. Lines are sanitized when read.
type guiJobOutput struct {
	mu         sync.Mutex
	lines      []string
	partial    string
	retained   int
	maxBytes   int
	maskEmails bool
}

func newGUIJobOutput() *guiJobOutput {
	return &guiJobOutput{maxBytes: guiJobOutputMaxByte}
}

func (o *guiJobOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.maxBytes <= 0 {
		o.maxBytes = guiJobOutputMaxByte
	}
	data := o.partial + string(p)
	for {
		idx := strings.IndexByte(data, '\n')
		if idx < 0 {
			break
		}
		line := strings.TrimSuffix(data[:idx], "\r")
		o.appendLineLocked(line)
		data = data[idx+1:]
	}
	if len(data) > o.maxBytes {
		data = tailBytes(data, o.maxBytes)
	}
	o.partial = data
	return len(p), nil
}

func (o *guiJobOutput) appendLineLocked(line string) {
	if line == "" {
		return
	}
	if len(line) > o.maxBytes {
		line = tailBytes(line, o.maxBytes)
	}
	cost := len(line) + 1
	o.lines = append(o.lines, line)
	o.retained += cost
	for o.retained > o.maxBytes && len(o.lines) > 1 {
		o.retained -= len(o.lines[0]) + 1
		o.lines = o.lines[1:]
	}
}

func tailBytes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	tail := s[len(s)-max:]
	for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
		tail = tail[1:]
	}
	return tail
}

func (o *guiJobOutput) Lines() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	raw := make([]string, 0, len(o.lines)+1)
	raw = append(raw, o.lines...)
	if o.partial != "" {
		raw = append(raw, strings.TrimSuffix(o.partial, "\r"))
	}
	out := make([]string, 0, len(raw))
	total := 0
	// Keep the newest lines within the retained output budget.
	for i := len(raw) - 1; i >= 0; i-- {
		clean := display.SanitizeControl(raw[i])
		if o.maskEmails {
			clean = guiMaskEmailAddresses(clean)
		}
		if clean == "" {
			continue
		}
		if len(clean) > o.maxBytes {
			clean = tailBytes(clean, o.maxBytes)
		}
		if total+len(clean) > o.maxBytes {
			if len(out) == 0 {
				clean = tailBytes(clean, o.maxBytes-total)
			} else {
				break
			}
		}
		total += len(clean)
		out = append(out, clean)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (b *guiBackend) pruneJobsLocked(now time.Time, maxAllowed int) {
	if b.jobs == nil {
		b.jobs = make(map[string]*guiJob)
		return
	}
	for id, job := range b.jobs {
		if !job.finishedAt.IsZero() && now.Sub(job.finishedAt) > guiJobRetention {
			delete(b.jobs, id)
		}
	}
	for len(b.jobs) > maxAllowed {
		var victimID string
		var victim *guiJob
		for id, job := range b.jobs {
			if job.finishedAt.IsZero() {
				continue
			}
			if victim == nil || job.finishedAt.Before(victim.finishedAt) {
				victim, victimID = job, id
			}
		}
		if victim == nil {
			for id, job := range b.jobs {
				if victim == nil || job.createdAt.Before(victim.createdAt) {
					victim, victimID = job, id
				}
			}
		}
		if victim == nil {
			break
		}
		if victim.finishedAt.IsZero() && victim.cancel != nil {
			victim.cancel()
		}
		delete(b.jobs, victimID)
	}
}

// shutdown cancels all active background jobs and waits briefly so child
// processes (e.g. codex login) can terminate and clean up temp staging dirs.
func (b *guiBackend) shutdown() {
	b.jobsMu.Lock()
	var waits []chan struct{}
	for _, job := range b.jobs {
		if job.finishedAt.IsZero() {
			if job.cancel != nil {
				job.cancel()
			}
			if job.done != nil {
				waits = append(waits, job.done)
			}
		}
	}
	b.jobsMu.Unlock()

	if len(waits) == 0 {
		return
	}
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for _, done := range waits {
		select {
		case <-done:
		case <-deadline.C:
			return
		}
	}
}

// startJob launches fn in the background under its own timeout context (derived
// from the server lifecycle context, never the HTTP request context) and
// returns the initial job view.
func (b *guiBackend) startJob(kind string, timeout time.Duration, fn func(context.Context, *guiJobOutput) (any, error)) guiJobView {
	view, _ := b.startJobInternal(kind, timeout, false, func(ctx context.Context, out *guiJobOutput, _ *os.File) (any, error) {
		return fn(ctx, out)
	})
	return view
}

func (b *guiBackend) startJobWithInput(kind string, timeout time.Duration, fn func(context.Context, *guiJobOutput, *os.File) (any, error)) (guiJobView, error) {
	return b.startJobInternal(kind, timeout, true, fn)
}

func (b *guiBackend) startJobInternal(kind string, timeout time.Duration, withInput bool, fn func(context.Context, *guiJobOutput, *os.File) (any, error)) (guiJobView, error) {
	parent := b.baseCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	var (
		inputReader *os.File
		inputWriter *os.File
		err         error
	)
	if withInput {
		inputReader, inputWriter, err = os.Pipe()
		if err != nil {
			cancel()
			return guiJobView{}, err
		}
	}
	out := newGUIJobOutput()
	if kind == "agy_login" {
		out.maskEmails = true
	}
	now := time.Now().UTC()

	b.jobsMu.Lock()
	b.pruneJobsLocked(now, guiMaxJobs-1)
	b.jobSeq++
	id := fmt.Sprintf("j%d", b.jobSeq)
	job := &guiJob{
		id:        id,
		kind:      kind,
		state:     "running",
		output:    out,
		createdAt: now,
		cancel:    cancel,
		done:      make(chan struct{}),
		input:     inputWriter,
	}
	b.jobs[id] = job
	view := job.view()
	b.jobsMu.Unlock()

	go func() {
		defer close(job.done)
		defer cancel()
		defer func() {
			if inputReader != nil {
				_ = inputReader.Close()
			}
			job.closeInput()
		}()
		defer func() {
			if r := recover(); r != nil {
				b.jobsMu.Lock()
				if job.finishedAt.IsZero() {
					job.state = "failed"
					job.message = display.SanitizeControl(fmt.Sprintf("internal error: %v", r))
					job.finishedAt = time.Now().UTC()
				}
				b.jobsMu.Unlock()
			}
		}()

		result, err := fn(ctx, out, inputReader)
		finish := time.Now().UTC()
		b.jobsMu.Lock()
		switch {
		case err != nil && errors.Is(ctx.Err(), context.Canceled):
			job.state = "canceled"
		case err != nil:
			job.state = "failed"
			job.message = display.SanitizeControl(err.Error())
		default:
			job.state = "succeeded"
			job.result = result
		}
		job.finishedAt = finish
		b.jobsMu.Unlock()
	}()

	return view, nil
}

var errGUIJobInputUnavailable = errors.New("job input unavailable")

func (j *guiJob) closeInput() {
	j.inputMu.Lock()
	if j.input != nil {
		_ = j.input.Close()
		j.input = nil
	}
	j.inputMu.Unlock()
}

func (j *guiJob) writeInput(line string) error {
	j.inputMu.Lock()
	defer j.inputMu.Unlock()
	if j.input == nil {
		return errGUIJobInputUnavailable
	}
	if _, err := j.input.Write([]byte(line + "\n")); err != nil {
		return errGUIJobInputUnavailable
	}
	return nil
}

func (b *guiBackend) jobView(id string) (guiJobView, bool) {
	b.jobsMu.Lock()
	defer b.jobsMu.Unlock()
	b.pruneJobsLocked(time.Now().UTC(), guiMaxJobs)
	job := b.jobs[id]
	if job == nil {
		return guiJobView{}, false
	}
	return job.view(), true
}

func (b *guiBackend) cancelJob(id string) (guiJobView, bool) {
	b.jobsMu.Lock()
	job := b.jobs[id]
	if job == nil {
		b.jobsMu.Unlock()
		return guiJobView{}, false
	}
	cancel := job.cancel
	done := job.done
	b.jobsMu.Unlock()

	if cancel != nil {
		cancel()
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}

	b.jobsMu.Lock()
	defer b.jobsMu.Unlock()
	if current := b.jobs[id]; current != nil {
		return current.view(), true
	}
	return job.view(), true
}

func writeGUIJobNotFound(w http.ResponseWriter) {
	writeAPIError(w, http.StatusNotFound, i18n.T("gui.api.job_not_found"), "job_not_found")
}

func guiJobIDFromPath(path, suffix string) string {
	const prefix = "/api/v1/jobs/"
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(path, prefix)
	if suffix != "" {
		if !strings.HasSuffix(rest, suffix) {
			return ""
		}
		rest = strings.TrimSuffix(rest, suffix)
	}
	if rest == "" || strings.Contains(rest, "/") {
		return ""
	}
	return rest
}

func (b *guiBackend) handleJobGet(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	id := guiJobIDFromPath(r.URL.Path, "")
	if id == "" {
		writeGUIJobNotFound(w)
		return
	}
	view, ok := b.jobView(id)
	if !ok {
		writeGUIJobNotFound(w)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (b *guiBackend) handleJobCancel(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	id := guiJobIDFromPath(r.URL.Path, "/cancel")
	if id == "" {
		writeGUIJobNotFound(w)
		return
	}
	view, ok := b.cancelJob(id)
	if !ok {
		writeGUIJobNotFound(w)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type guiJobInputRequest struct {
	Input string `json:"input"`
}

func normalizeGUIJobInput(raw string) (string, bool) {
	raw = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, raw)
	line := strings.TrimSpace(raw)
	if line == "" || len(line) > 4096 {
		return "", false
	}
	for _, r := range line {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return line, true
}

func (b *guiBackend) writeJobInput(id, line string) (found, sent bool) {
	b.jobsMu.Lock()
	job := b.jobs[id]
	if job == nil {
		b.jobsMu.Unlock()
		return false, false
	}
	running := job.finishedAt.IsZero()
	b.jobsMu.Unlock()
	if !running {
		return true, false
	}
	return true, job.writeInput(line) == nil
}

func (b *guiBackend) handleJobInput(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	id := guiJobIDFromPath(r.URL.Path, "/input")
	if id == "" {
		writeGUIJobNotFound(w)
		return
	}
	var req guiJobInputRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	line, ok := normalizeGUIJobInput(req.Input)
	if !ok {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.job_input_invalid"), "job_input_invalid"))
		return
	}
	found, sent := b.writeJobInput(id, line)
	if !found {
		writeGUIJobNotFound(w)
		return
	}
	if !sent {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.job_input_unavailable"), "job_input_unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
