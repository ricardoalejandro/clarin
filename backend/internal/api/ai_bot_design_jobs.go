package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/aibot"
	"github.com/naperu/clarin/internal/repository"
)

// Only job metadata and a short-lived result are retained for a poll after
// reconnection. Screens, prompts and keys are not part of the job registry.
type aiDesignJobs struct {
	mu     sync.Mutex
	jobs   map[uuid.UUID]*designJob
	images map[uuid.UUID]designImage
}
type designJob struct {
	owner       designOwner
	revision    int64
	bot         uuid.UUID
	voice       string
	keyRevision int64
	digest      [32]byte
	cancel      context.CancelFunc
	running     bool
	waiters     int
	state       designState
}
type designState struct {
	Issue        *aibot.DesignIssue `json:"issue,omitempty"`
	FailedPhase  string             `json:"failed_phase,omitempty"`
	Success      bool               `json:"success"`
	Account      uuid.UUID          `json:"account_id"`
	ID           uuid.UUID          `json:"operation_id"`
	Engine       aibot.DesignEngine `json:"engine"`
	Status       string             `json:"status"`
	Waiting      bool               `json:"waiting_for_capacity,omitempty"`
	Rules        string             `json:"rules,omitempty"`
	Scenarios    string             `json:"scenarios,omitempty"`
	Missing      string             `json:"missing,omitempty"`
	Detail       string             `json:"detail,omitempty"`
	ChooseEngine bool               `json:"choose_engine,omitempty"`
	Findings     []aibot.Finding    `json:"findings,omitempty"`
	Proposal     *aibot.Design      `json:"proposal,omitempty"`
}

var errReviewBudget = errors.New("Necesitas 3 consultas disponibles para la revisión profunda.")
var errDesignBusy = errors.New("Ya hay una consulta de diseño en curso. Espera a que termine.")
var errDesignScreens = errors.New("Revisa tus capturas. Admitimos hasta tres y 8 MB en total. Si caducaron, vuelve a enviar la consulta.")
var errDesignReplay = errors.New("La consulta corresponde a otro borrador o sesión. Actualiza la configuración antes de continuar.")

// claim is idempotent for the same session, operation and complete request.
// Reusing a key with a different snapshot, phase or screenshots is rejected.
func (j *aiDesignJobs) claim(owner designOwner, in designInput, deep bool) (*designJob, context.Context, [][]byte, error) {
	raw, err := json.Marshal(struct {
		Input designInput
		Deep  bool
	}{in, deep})
	if err != nil {
		return nil, nil, nil, err
	}
	digest := sha256.Sum256(raw)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.jobs == nil {
		j.jobs = make(map[uuid.UUID]*designJob)
	}
	if other := j.jobs[in.ID]; other != nil {
		if other.owner != owner || other.digest != digest {
			return nil, nil, nil, errDesignReplay
		}
		return other, nil, nil, nil
	}
	count, own := 0, 0
	for _, other := range j.jobs {
		if !other.running {
			continue
		}
		count++
		if other.owner.actor.Account == owner.actor.Account {
			own++
			if other.owner.actor.User == owner.actor.User {
				return nil, nil, nil, errDesignBusy
			}
		}
	}
	if count >= 8 || own >= 2 || len(j.jobs) >= 256 {
		return nil, nil, nil, errDesignBusy
	}
	screens, ok := j.claimImages(owner, in.Attachments)
	if !ok {
		return nil, nil, nil, errDesignScreens
	}
	expiry := aibot.DesignTimeout + 10*time.Second
	state := designState{Success: true, ID: in.ID, Account: owner.actor.Account, Engine: in.Engine, Status: "designing"}
	if deep {
		// Two parallel checks and then synthesis can each have to wait
		// for one rolling private window before the first provider call.
		expiry = 2 * (expiry + designSlotWindow)
		state.Status = "reviewing"
		state.Rules = "running"
		state.Scenarios = "running"
	}
	ctx, cancel := context.WithTimeout(context.Background(), expiry)
	job := &designJob{owner: owner, revision: in.Revision, bot: in.Bot, voice: in.Profile.Voice, keyRevision: in.KeyRevision,
		digest: digest, cancel: cancel, running: true, state: state}
	j.jobs[in.ID] = job
	return job, ctx, screens, nil
}
func (j *aiDesignJobs) view(job *designJob) designState {
	j.mu.Lock()
	defer j.mu.Unlock()
	state := job.state
	state.Waiting = job.waiters > 0 && (state.Status == "reviewing" || state.Status == "synthesizing")
	return state
}
func (j *aiDesignJobs) lookup(id uuid.UUID, owner designOwner) *designJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	if job := j.jobs[id]; job != nil && job.owner == owner {
		return job
	}
	return nil
}
func (j *aiDesignJobs) stop(job *designJob, status string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if status == "cancelled" && !job.running {
		// Deleting a completed result cannot cancel a provider call retroactively.
		if job.state.Status != "complete" && job.state.Status != "partial" {
			return
		}
		status = "discarded"
	}
	job.cancel()
	state := &job.state
	state.Status = status
	state.Proposal = nil
	state.Findings = nil
	state.Detail = ""
	state.Issue = nil
	state.FailedPhase = ""
	state.ChooseEngine = false
	if state.Rules == "running" {
		state.Rules = status
	}
	if state.Scenarios == "running" {
		state.Scenarios = status
	}
}
func (j *aiDesignJobs) finish(job *designJob, proposal aibot.Design, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	job.running = false
	job.cancel()
	state := &job.state
	// Retain only the bounded, immutable result. Durable phase IDs additionally
	// prevent a disconnected client from re-executing an expired operation.
	id := state.ID
	time.AfterFunc(8*time.Minute, func() {
		j.mu.Lock()
		delete(j.jobs, id)
		j.mu.Unlock()
	})
	if state.Status == "cancelled" || state.Status == "stale" {
		return
	}
	if err == repository.ErrAIBotConflict || err == repository.ErrAIBotDenied {
		state.Status = "stale"
		state.Findings = nil
		state.Detail = ""
		return
	}
	if err != nil {
		state.FailedPhase = state.Status
		if state.Rules == "running" {
			state.Rules = "failed"
		}
		if state.Scenarios == "running" {
			state.Scenarios = "failed"
		}
		state.Status = "failed"
		state.Findings = nil
		state.Issue, _ = err.(*aibot.DesignIssue)
		// Keep the opaque reference useful after this in-memory result expires.
		// Never log the provider response, prompt or error text.
		code := "unknown"
		if state.Issue != nil {
			code = state.Issue.Code
		} else {
			switch err {
			case aibot.ErrDesignIncomplete:
				code = "incomplete"
			case aibot.ErrDesignAccess, aibot.ErrDesignEffort:
				code = "engine"
			case aibot.ErrTimeout, context.DeadlineExceeded:
				code = "timeout"
			case aibot.ErrNetwork, aibot.ErrUnavailable, aibot.ErrCertificate:
				code = "unavailable"
			case aibot.ErrKey:
				code = "key"
			case repository.ErrAIPrivateRate, repository.ErrAIPrivateDaily, repository.ErrAIBotLimit, errReviewBudget:
				code = "capacity"
			case aibot.ErrQuota:
				code = "provider_limit"
			case aibot.ErrDesignInput:
				code = "input"
			default:
				state.Issue = &aibot.DesignIssue{Code: "invalid"}
			}
		}
		slog.Warn("design_failed", "operation", state.ID.String(), "phase", state.FailedPhase, "code", code)
		state.Detail = designDetail(err)
		state.ChooseEngine = err == aibot.ErrDesignAccess || err == aibot.ErrDesignEffort
		return
	}
	state.Status = "complete"
	if state.Missing != "" {
		state.Status = "partial"
	}
	state.Proposal = &proposal
}
func designDetail(err error) string {
	if e, ok := err.(*aibot.DesignIssue); ok {
		return e.Error()
	}
	if err == aibot.ErrUnsafe {
		return "No pudimos validar la propuesta. Tu borrador sigue intacto."
	}
	switch err {
	case errReviewBudget, aibot.ErrCertificate, aibot.ErrNetwork, aibot.ErrTimeout, aibot.ErrKey, aibot.ErrQuota, aibot.ErrUnavailable,
		aibot.ErrDesignAccess, aibot.ErrDesignEffort, aibot.ErrDesignInput, aibot.ErrDesignIncomplete,
		repository.ErrAIPrivateRate, repository.ErrAIPrivateDaily, repository.ErrAIBotLimit:
		return err.Error()
	case context.DeadlineExceeded:
		return aibot.ErrTimeout.Error()
	}
	return "No se completó la consulta de diseño. Conservamos tus indicaciones y el borrador."
}

type designCall func(context.Context, aibot.DesignOptions) (aibot.Design, error)

const designSlotWindow = 63 * time.Second

// ErrAIPrivateRate can only come from the local reservation, before a
// charge or a provider request. A fresh reservation rechecks session,
// draft, membership and limits. Never replay a call after a provider error.
func (j *aiDesignJobs) reviewPhase(ctx context.Context, job *designJob, opts aibot.DesignOptions, call designCall) (aibot.Design, error) {
	deadline := time.Now().Add(designSlotWindow)
	waiting := false
	defer func() {
		if waiting {
			j.mu.Lock()
			job.waiters--
			j.mu.Unlock()
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return aibot.Design{}, err
		}
		result, err := call(ctx, opts)
		if err != repository.ErrAIPrivateRate || !time.Now().Before(deadline) {
			return result, err
		}
		if !waiting {
			j.mu.Lock()
			job.waiters++
			j.mu.Unlock()
			waiting = true
		}
		select {
		case <-ctx.Done():
			return aibot.Design{}, ctx.Err()
		case <-time.After(min(3*time.Second, time.Until(deadline))):
		}
	}
}

// Parallel reviewers are read-only. Never fall through to an ordinary
// generation if both checks fail or if the operator cancels.
func (j *aiDesignJobs) execute(ctx context.Context, job *designJob, options aibot.DesignOptions, deep bool, call designCall) {
	defer func() {
		for _, screen := range options.Screens {
			clear(screen)
		}
	}()
	if !deep {
		proposal, err := call(ctx, options)
		j.finish(job, proposal, err)
		return
	}
	type result struct {
		phase    string
		findings []aibot.Finding
		err      error
	}
	results := make(chan result, 2)
	for _, phase := range []string{aibot.CheckRules, aibot.CheckScenarios} {
		args := options
		args.Phase = phase
		go func() {
			answer, err := j.reviewPhase(ctx, job, args, call)
			results <- result{args.Phase, answer.Findings, err}
		}()
	}
	var rules, scenarios []aibot.Finding
	var failure error
	for range 2 {
		r := <-results
		j.mu.Lock()
		state := &job.state
		if state.Status == "reviewing" {
			mark := &state.Rules
			if r.phase == aibot.CheckScenarios {
				mark = &state.Scenarios
				scenarios = r.findings
			} else {
				rules = r.findings
			}
			*mark = "complete"
			if r.err != nil {
				*mark = "failed"
				failure = r.err
				state.Missing = r.phase
				state.Detail = designDetail(failure)
			}
		}
		j.mu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		j.finish(job, aibot.Design{}, err)
		return
	}
	if rules == nil && scenarios == nil {
		if failure == nil {
			failure = aibot.ErrUnsafe
		}
		j.finish(job, aibot.Design{}, failure)
		return
	}
	options.Phase = aibot.Synthesize
	options.Findings = aibot.MergeFindings(rules, scenarios)
	j.mu.Lock()
	if job.state.Status == "reviewing" {
		job.state.Status = "synthesizing"
		job.state.Findings = options.Findings
		options.Missing = job.state.Missing
	}
	j.mu.Unlock()
	if err := ctx.Err(); err != nil {
		j.finish(job, aibot.Design{}, err)
		return
	}
	proposal, err := j.reviewPhase(ctx, job, options, call)
	j.finish(job, proposal, err)
}
