package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
)

func (s *Server) startMetaStudio() {
	m := s.metaStudio
	if m == nil || m.store.DB == nil || m.store.Cipher == nil || m.access == nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); m.run(ctx) }()
	s.app.Hooks().OnShutdown(func() error { stop(); <-done; return nil })
}

// Bounded fan-out and a durable queue. An intermediate upload never occupies
// a worker while Meta processes a video. No client request waits for a post.
func (m *metaStudio) run(ctx context.Context) {
	poll := time.NewTicker(2 * time.Second)
	defer poll.Stop()
	sweep := time.NewTicker(time.Minute)
	defer sweep.Stop()
	slots := make(chan struct{}, 3)
	var group sync.WaitGroup
	defer group.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweep.C:
			op, stop := context.WithTimeout(ctx, 4*time.Second)
			err := m.store.Maintain(op)
			stop()
			if err != nil {
				log.Printf("[Meta] maintenance unavailable (%T)", err)
			}
			continue
		case <-poll.C:
		case <-m.wake:
		}
		for len(slots) < cap(slots) && ctx.Err() == nil {
			claim, stop := context.WithTimeout(ctx, 4*time.Second)
			o, err := m.store.Claim(claim)
			stop()
			if errors.Is(err, pgx.ErrNoRows) {
				break
			}
			if err != nil {
				log.Printf("[Meta] queue unavailable (%T)", err)
				break
			}
			slots <- struct{}{}
			group.Go(func() {
				defer func() {
					<-slots
					select {
					case m.wake <- struct{}{}:
					default:
					}
					if rec := recover(); rec != nil {
						// Never replay a potentially completed operation. Maintenance
						// will surface the interrupted lease as unconfirmed.
						log.Printf("[Meta] interrupted operation (%T)", rec)
					}
				}()
				m.execute(ctx, o)
			})
		}
	}
}

func (m *metaStudio) execute(parent context.Context, o repository.MetaOperation) {
	ctx, stop := context.WithTimeout(parent, 90*time.Second)
	defer stop()
	wait := m.advance(ctx, &o)
	save, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	if err := m.store.Finish(save, o, wait); err != nil {
		log.Printf("[Meta] unable to persist result (%T)", err)
	}
}

func (m *metaStudio) advance(ctx context.Context, o *repository.MetaOperation) time.Duration {
	last := o.Progress
	// The final POST of a Facebook reel is followed by an asynchronous
	// status read. Losing authorization at this point is not a failed send.
	if o.AwaitingConfirmation {
		defer func() {
			if o.State == "failed" {
				o.State, o.Feedback = "unknown", metastudio.ErrUnconfirmed.Error()
			}
		}()
	}
	o.State, o.Progress, o.Feedback = "failed", nil, "No se pudo comprobar la autorización de esta cuenta."
	if o.Generation == nil || o.ApprovedAt == nil || m.access == nil || ctx.Err() != nil {
		return 0
	}
	due := *o.ApprovedAt
	if o.ScheduledAt != nil {
		due = *o.ScheduledAt
	}
	if o.Steps > 200 || (o.Steps == 1 && time.Since(due) > 15*time.Minute) || time.Since(due) > time.Hour {
		o.Feedback = "Pasó la hora prevista. Comprueba el estado en Meta antes de volver a programar."
		if len(last) > 0 {
			o.State = "unknown"
		}
		return 0
	}
	read, write, err := m.store.Rights(ctx, o.Actor)
	if err != nil || !read || !write {
		return 0
	}
	active, err := m.access(ctx, o.Actor.Account)
	if err != nil || !active {
		return 0
	}
	data, err := m.openContent(*o)
	if err != nil {
		return 0
	}
	s, err := m.source(ctx, o.Actor, metaConnectionRef{o.Provider, *o.Generation}, true)
	if err != nil {
		o.Feedback = metastudio.Feedback(err)
		return 0
	}
	if err = m.verify(ctx, &data, *o, s); err != nil {
		o.Feedback = metastudio.Feedback(err)
		return 0
	}
	stillAuthorized := func(ctx context.Context) bool {
		active, err := m.access(ctx, o.Actor.Account)
		if err != nil || !active {
			return false
		}
		read, write, err := m.store.Rights(ctx, o.Actor)
		return err == nil && read && write && m.store.MayWrite(ctx, *o)
	}
	var output any
	o.Feedback = ""
	if o.Provider == metastudio.Paid {
		tool, e := s.tool(o.Action)
		if e != nil || tool.Mode == "read" || data.Contract == "" || o.Steps != 1 {
			o.Feedback = metastudio.ErrCatalog.Error()
			return 0
		}
		paid := m.ads
		paid.BeforeWrite = stillAuthorized
		output, err = paid.Call(ctx, s.token, tool, data.Arguments)
	} else {
		var state json.RawMessage
		if len(last) > 0 {
			plain, e := m.store.Open(o.Actor, "progress", o.ID, last)
			if e != nil {
				o.Feedback = "No se pudo verificar el progreso de la publicación."
				return 0
			}
			state = json.RawMessage(plain)
		}
		var progress metastudio.OrganicProgress
		activeOperation := *o
		activeOperation.State = "running"
		resolved, e := m.resolveMetaAssets(ctx, activeOperation, *data.Post, true)
		if e != nil {
			o.Feedback = metastudio.Feedback(e)
			return 0
		}
		organic := m.social
		organic.BeforeWrite = stillAuthorized
		progress, err = organic.Advance(ctx, s.token, resolved, state)
		if err == nil {
			switch {
			case progress.PublishedID != "":
				output = map[string]string{"id": progress.PublishedID, "platform": data.Post.Platform}
			case len(progress.State) > 0 && progress.Wait > 0:
				o.Progress, err = m.store.Seal(o.Actor, "progress", o.ID, string(progress.State))
				if err == nil {
					o.State = "waiting"
					o.AwaitingConfirmation = progress.AwaitingConfirmation
					return progress.Wait
				}
				err = metastudio.ErrUnconfirmed
			default:
				err = metastudio.ErrUnconfirmed
			}
		}
	}
	if err != nil {
		o.Feedback = metastudio.Feedback(err)
		if errors.Is(err, metastudio.ErrUnconfirmed) {
			o.State = "unknown"
		}
		return 0
	}
	result, err := json.Marshal(output)
	if err == nil {
		o.Result, err = m.store.Seal(o.Actor, "result", o.ID, string(result))
	}
	if err != nil {
		o.State, o.Feedback = "unknown", metastudio.ErrUnconfirmed.Error()
		return 0
	}
	o.State = "completed"
	return 0
}
