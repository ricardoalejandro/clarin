package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

const testAgreement = "El sábado nos encontramos en el Aula del Patio a las 17:00."

func (l *intakeLab) seedDialogue(n, position int) {
	l.t.Helper()
	// Before the current publication. A customer message adjacent to the
	// human agreement supplies context; a later edit or secret must not.
	l.exec(`INSERT INTO messages(account_id,device_id,chat_id,provider,message_id,from_jid,message_type,body,is_from_me,sender,timestamp,created_at,status)
	SELECT $1,$2,$3,$4,'history-'||i,CASE WHEN i=$7 THEN '51900000000@s.whatsapp.net' ELSE $5::text END,'text',
	CASE WHEN i=$7 THEN $8::text WHEN i=$7+1 THEN 'Llevaré el cuaderno rojo.' ELSE 'Una consulta distinta de prueba '||i END,
	i=$7,CASE WHEN i=$7 THEN '{"origin":"manual"}'::jsonb END,ts,ts,'sent'
	FROM generate_series(1,$6::integer) q(i) CROSS JOIN LATERAL(SELECT now()-interval '26 hours' + i*interval '1 second' ts) t`, l.actor.Account, l.device, l.chat, l.provider, l.jid, n, position, testAgreement)
}

func historyContains(c domain.AIConversationContext, needle string) bool {
	return slices.ContainsFunc(c.History, func(h domain.AIRecall) bool { return strings.Contains(h.Body, needle) })
}

func TestAIRequestRecallWindowsPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, size := range []int{50, 500, 5000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
			l.seedDialogue(size, 2)
			l.seedOtherAgreements()
			extra, err := l.s.repos.Chat.GetOrCreate(l.ctx, l.actor.Account, l.device, "51900000444@s.whatsapp.net", "Otra identidad")
			l.check(err)
			l.exec(`INSERT INTO messages(account_id,device_id,chat_id,provider,message_id,body,is_from_me,sender,timestamp,created_at,status,is_revoked,is_edited,is_view_once)
			SELECT $1,$2,CASE WHEN n=1 THEN $3::uuid ELSE $4::uuid END,$5,'other-'||n,
			CASE WHEN n=6 THEN 'persona@example.invalid' ELSE 'Otra cita a las 19:00. Prueba '||n END,true,
			CASE WHEN n=7 THEN '{"origin":"history"}'::jsonb ELSE '{"origin":"manual"}'::jsonb END,
			now()-interval '25 hours',now()-interval '25 hours',CASE WHEN n=5 THEN 'failed' ELSE 'sent' END,n=2,n=3,n=4 FROM generate_series(1,7)t(n)`, l.actor.Account, l.device, extra.ID, l.chat, l.provider)
			l.exec("ANALYZE messages")
			m := l.ingest("¿A qué hora quedamos?", "")
			run := l.claim()
			// Rewind only this test reservation. No worker, send or external
			// model is attached. Measure the full read/authorization path.
			for _, position := range []int{2, size / 2, size - 1} {
				l.exec(`UPDATE messages SET is_from_me=false,sender=NULL,from_jid=$2,body='Otro tema'
					WHERE account_id=$1 AND message_id LIKE 'history-%' AND (is_from_me OR body='Llevaré el cuaderno rojo.')`, l.actor.Account, l.jid)
				l.exec(`UPDATE messages SET is_from_me=true,sender='{"origin":"manual"}',from_jid='51900000000@s.whatsapp.net',body=$3 WHERE account_id=$1 AND message_id=$2`, l.actor.Account, fmt.Sprintf("history-%d", position), testAgreement)
				l.exec("UPDATE messages SET body='Llevaré el cuaderno rojo.' WHERE account_id=$1 AND message_id=$2", l.actor.Account, fmt.Sprintf("history-%d", position+1))
				var samples []time.Duration
				var length, total, count int
				l.check(pool.QueryRow(l.ctx, "SELECT sum(octet_length(body)) FROM messages WHERE account_id=$1 AND chat_id=$2 AND message_id LIKE 'history-%'", l.actor.Account, l.chat).Scan(&total))
				for attempt := 0; attempt <= 7; attempt++ {
					l.exec("UPDATE ai_bot_runs SET state='processing',requested_at=NULL WHERE account_id=$1 AND id=$2", run.Account, run.ID)
					started := time.Now()
					job, err := l.s.repos.Bot.ReserveAI(l.ctx, run)
					elapsed := time.Since(started)
					l.check(err)
					if attempt > 0 {
						samples = append(samples, elapsed)
					}
					c := job.Profile.RuntimeConversation
					payload, _ := json.Marshal(c.History)
					length, count = len(payload), len(c.History)
					if !historyContains(c, testAgreement) || !historyContains(c, "cuaderno rojo") || historyContains(c, "Otra cita") || historyContains(c, "example.invalid") || historyContains(c, "Ajena") || length > 2300 || count > 8 || len(job.History) > 0 || job.Incoming != m.ID {
						t.Errorf("position=%d hits=%d bytes=%d agreement=%t neighbor=%t wrong source=%t", position, count, length, historyContains(c, testAgreement), historyContains(c, "cuaderno rojo"), historyContains(c, "Otra cita"))
						break
					}
				}
				if len(samples) > 0 {
					slices.Sort(samples)
					t.Logf("n=%d position=%d median=%s p95=%s selected=%d JSON_bytes=%d full_text_bytes=%d", size, position, samples[len(samples)/2], samples[len(samples)-1], count, length, total)
				}
			}
			l.check(l.s.repos.Bot.FinishAI(l.ctx, run, "skipped", nil))
			if l.attempts > 0 || l.calls > 0 {
				t.Fatal("benchmark made a live request")
			}
		})
	}
}

func TestAIRequestRecallAfterHumanAndForgetPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, action := range []string{"forget", "clear_context"} {
		t.Run(action, func(t *testing.T) {
			l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
			l.turn(l.first())
			bots := l.s.repos.Bot
			view := func() *repository.AIBotConversation {
				row, err := bots.AIConversation(l.ctx, l.actor, l.chat)
				l.check(err)
				if row == nil {
					t.Fatal("missing conversation")
				}
				return row
			}
			// A human intervention holds the next turn without touching the
			// request. Resuming itself must not run a model or enqueue a send.
			l.exec(`INSERT INTO messages(account_id,device_id,chat_id,provider,message_id,body,is_from_me,sender,timestamp,created_at,status)
				VALUES ($1,$2,$3,$4,'team-agreement',$5,true,'{"origin":"manual"}',now(),clock_timestamp(),'sent')`, l.actor.Account, l.device, l.chat, l.provider, testAgreement)
			row := view()
			if row.State != "human" {
				t.Fatalf("manual reply left chat in %s", row.State)
			}
			l.check(bots.ControlAIConversation(l.ctx, l.actor, l.bot, l.publication, l.chat, row.Version, false))
			if l.attempts != 1 || l.calls != 1 || view().State != "automatic" {
				t.Fatal("resume itself generated work")
			}
			question := "¿A qué hora quedamos?"
			if action == "clear_context" {
				question = "¿Hora?"
			}
			l.turn(question, domain.AIBotReply{Text: "El sábado a las 17:00."})
			if !l.last.Presented || !historyContains(l.last, testAgreement) || len(l.last.People) != 1 || strings.Contains(l.lastAnswer, "asistente virtual") {
				t.Fatal("resume lost the human agreement, request or presentation")
			}
			cmd := repository.AIMemoryCommand{PublicationID: l.publication, Action: "view"}
			memory, err := bots.AIAgentMemory(l.ctx, l.actor, l.bot, l.chat, cmd)
			l.check(err)
			cmd.Action, cmd.Version, cmd.Confirmed = action, memory.Version, true
			_, err = bots.AIAgentMemory(l.ctx, l.actor, l.bot, l.chat, cmd)
			l.check(err)
			l.exec(`UPDATE ai_agent_memory SET expires_at=now()-interval '1 hour',context_after=now()-interval '2 hours' WHERE account_id=$1`, l.actor.Account)
			l.check(bots.SweepAI(l.ctx))
			if l.count("ai_agent_memory") != 0 || l.count("ai_agent_context") != 1 {
				t.Fatal("fixture did not exercise retention")
			}
			// A late sync of an older message and a quote pointing at another
			// retained copy both remain hidden from a fresh repository.
			l.exec(`INSERT INTO messages(account_id,device_id,chat_id,provider,message_id,body,is_from_me,sender,timestamp,created_at,status)
				VALUES ($1,$2,$3,$4,$5,$6,false,NULL,now()-interval '2 days',clock_timestamp(),'received')`, l.actor.Account, l.device, l.chat, l.provider, uuid.NewString(), testAgreement)
			l.s.repos = repository.NewRepositories(pool)
			l.w.repo = l.s.repos.Bot
			l.ingest("¿Qué dijo el encargado?", "team-agreement")
			l.run("sent", domain.AIBotReply{Text: "¿A qué charla te refieres?", Clarification: true})
			if len(l.last.History) != 0 || len(l.last.People) != 0 || !l.last.Presented {
				t.Fatal("reconstructed the forgotten agreement or lost service identity")
			}
			l.pending(1)
		})
	}
}

// C2 shares contact, account and peer but uses a different line. C3 has
// another tenant with the same displayed name, sender and destination.
func (l *intakeLab) seedOtherAgreements() {
	l.t.Helper()
	line, chat := uuid.New(), uuid.New()
	l.exec(`INSERT INTO devices(id,account_id,name,provider,status)
		VALUES ($1,$2,'Aula','whatsapp_cloud_api','connected')`, line, l.actor.Account)
	l.exec(`INSERT INTO chats(id,account_id,contact_id,device_id,name,jid,channel_key,last_message_at,binding_revision)
		SELECT $1,account_id,contact_id,$2,name,jid,'whatsapp_cloud_api:'||$2::uuid::text,now(),4
		FROM chats WHERE id=$3 AND account_id=$4`, chat, line, l.chat, l.actor.Account)
	foreign := newIntakeLab(l.t, l.pool, domain.DeviceProviderWhatsAppWeb, false)
	for _, row := range []struct {
		account, line, chat uuid.UUID
		channel, id, body   string
	}{
		{l.actor.Account, line, chat, domain.DeviceProviderWhatsAppCloudAPI, "c2-cita", "Ajena C2. El sábado quedamos a las 13:00."},
		{foreign.actor.Account, foreign.device, foreign.chat, foreign.provider, "c3-cita", "Ajena C3. El sábado quedamos a las 14:00."},
	} {
		l.exec(`INSERT INTO messages(account_id,device_id,chat_id,provider,message_id,body,is_from_me,sender,timestamp,created_at,status)
			VALUES ($1,$2,$3,$4,$5,$6,true,'{"origin":"manual"}',now()-interval '23 hours',now()-interval '23 hours','sent')`,
			row.account, row.line, row.chat, row.channel, row.id, row.body)
	}
}

func TestAIRequestRecallClosesAndQuotesPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	l := newIntakeLab(t, pool, domain.DeviceProviderWhatsAppWeb, false)
	l.seedDialogue(50, 25)
	l.seedOtherAgreements()
	for _, check := range []struct {
		input, quote string
		agreement    bool
	}{
		{"gracias", "", false},
		{"¿Hora?", "c2-cita", true},
		{"Ok", "c3-cita", false},
		{"¿Y?", "history-25", true},
	} {
		l.ingest(check.input, check.quote)
		// No free-text model guess is allowed to authorize a change based
		// on another conversation's participant or quoted message.
		l.run("sent", domain.AIBotReply{Text: "A tu disposición."})
		if check.agreement != historyContains(l.last, testAgreement) || historyContains(l.last, "Ajena") || l.count("ai_chat_requests") > 0 || l.count("ai_agent_handoffs") > 0 {
			t.Fatalf("incorrect lookup for quote %q, history length %d", check.quote, len(l.last.History))
		}
	}
}

func TestAIRequestRecallNamedActivityPostgres(t *testing.T) {
	pool := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	for _, tc := range []struct{ label, provider, question, filler string }{
		{"unaccented topic", domain.DeviceProviderWhatsAppWeb, "¿A qué hora nos vemos para ceramica?", "Nos encontramos a las 11:30 para la lectura"},
		{"whole words", domain.DeviceProviderWhatsAppWeb, "¿A qué hora quedamos?", "Ahora está listo el documento"},
		{"topic at the end", domain.DeviceProviderWhatsAppCloudAPI, "¿Recuerdas lo que hablamos hace unos días sobre qué llevar a la clase de cerámica?", "Nos encontramos a las 11:30 para la lectura"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			l := newIntakeLab(t, pool, tc.provider, false)
			// The named class predates a long run of other human appointments.
			// Its nearest correction, absent from the question, must travel with it.
			l.exec(`INSERT INTO messages(account_id,device_id,chat_id,provider,message_id,from_jid,message_type,body,is_from_me,sender,timestamp,created_at,status,is_edited)
			SELECT $1,$2,$3,$4,'activity-'||i,'51900000000@s.whatsapp.net','text',
			CASE i WHEN 1 THEN 'Taller de Cerámica a las 15:30. Trae un mandil.'
			  WHEN 2 THEN 'Corrección, el horario cambió a las 16:45. Usa el mandil verde.'
			  WHEN 80 THEN 'Taller de Cerámica a las 21:00. Texto retirado.'
			  ELSE $5::text||' '||i||'.' END,
			true,'{"origin":"manual"}'::jsonb,ts,ts,'sent',i=80
			FROM generate_series(1,80) q(i) CROSS JOIN LATERAL(SELECT now()-interval '50 hours' + i*interval '10 minutes' ts) t`, l.actor.Account, l.device, l.chat, l.provider, tc.filler)
			l.ingest(tc.question, "")
			run := l.claim()
			job, err := l.s.repos.Bot.ReserveAI(l.ctx, run)
			l.check(err)
			ctx := job.Profile.RuntimeConversation
			payload, _ := json.Marshal(ctx.History)
			if !historyContains(ctx, "Taller de Cerámica a las 15:30") || !historyContains(ctx, "mandil verde") || historyContains(ctx, "Texto retirado") || len(payload) > 2300 || len(ctx.History) > 8 {
				var hits []string
				for _, h := range ctx.History {
					hits = append(hits, h.Body)
				}
				t.Errorf("history with unrelated appointments: %s", strings.Join(hits, " / "))
			}
			l.check(l.s.repos.Bot.FinishAI(l.ctx, run, "skipped", nil))
		})
	}
}
