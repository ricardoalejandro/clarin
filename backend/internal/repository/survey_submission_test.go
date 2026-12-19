package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func TestSameSurveyAnswers(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	upload, other := uuid.New(), uuid.New()
	uploadCopy := upload
	stored := []domain.SurveyAnswer{
		{QuestionID: first, Value: "Árbol\n2"},
		{QuestionID: second, UploadID: &upload, FileURL: "/api/public/survey-files/stored"},
	}
	file := domain.SurveyAnswer{QuestionID: second, UploadID: &uploadCopy}
	if !sameSurveyAnswers(stored, []domain.SurveyAnswer{file, stored[0]}) {
		t.Fatal("order, generated URL or pointer identity changed the comparison")
	}
	for name, changed := range map[string][]domain.SurveyAnswer{
		"changed text":   {{QuestionID: first, Value: "Árbol 2"}, file},
		"wrong question": {{QuestionID: uuid.New(), Value: "Árbol\n2"}, file},
		"wrong upload":   {stored[0], {QuestionID: second, UploadID: &other}},
		"omitted upload": {stored[0], {QuestionID: second}},
		"added upload":   {{QuestionID: first, Value: stored[0].Value, UploadID: &other}, file},
		"duplicate":      {stored[0], stored[0]},
		"missing":        {file},
	} {
		t.Run(name, func(t *testing.T) {
			if sameSurveyAnswers(stored, changed) {
				t.Fatal("different response accepted as an identical retry")
			}
		})
	}
}

func TestPublicSurveySubmissionRetry(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	f := integrityProgram(t, pool)
	repo := &SurveyRepository{db: pool}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	survey, question := uuid.New(), uuid.New()
	integrityExec(t, pool, `INSERT INTO surveys(id,account_id,name,slug,status,audience_mode) VALUES($1,$2,'Public retry',$3,'active','public')`, survey, f.account, survey.String())
	integrityExec(t, pool, `INSERT INTO survey_questions(id,survey_id,order_index,type,title) VALUES($1,$2,0,'short_text','Comment')`, question, survey)
	for _, tracked := range []bool{false, true} {
		token := uuid.New()
		if tracked {
			if err := repo.TrackSession(ctx, domain.SurveySessionEvent{SurveyID: survey, AccountID: f.account, RespondentToken: token, Source: "direct", Phase: domain.SurveySessionOpened}); err != nil {
				t.Fatal(err)
			}
		}
		submit := func(account, questionID uuid.UUID, value string) (uuid.UUID, error) {
			now := time.Now().UTC()
			response := &domain.SurveyResponse{SurveyID: survey, AccountID: account, RespondentToken: token.String(), Source: "direct", StartedAt: now, CompletedAt: &now}
			err := repo.CreateResponse(ctx, response, []domain.SurveyAnswer{{QuestionID: questionID, Value: value}})
			return response.ID, err
		}
		// A failed answer insert must roll back the response and release the session.
		if _, err := submit(f.account, uuid.New(), "invalid"); err == nil {
			t.Fatal("invalid question accepted")
		}
		type result struct {
			id  uuid.UUID
			err error
		}
		results := make(chan result, 4)
		start := make(chan struct{})
		for range cap(results) {
			go func() {
				<-start
				id, err := submit(f.account, question, "Respuesta")
				results <- result{id, err}
			}()
		}
		close(start)
		var id uuid.UUID
		for range cap(results) {
			got := <-results
			if got.err != nil || got.id == uuid.Nil || (id != uuid.Nil && got.id != id) {
				t.Fatalf("tracked=%t: response %s, expected %s, error %v", tracked, got.id, id, got.err)
			}
			id = got.id
		}
		if _, err := submit(f.account, question, "Otra"); !errors.Is(err, ErrSurveySessionAlreadyAnswered) {
			t.Fatalf("conflicting retry: %v", err)
		}
		if _, err := submit(uuid.New(), question, "Respuesta"); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("cross-account retry: %v", err)
		}
		var count int
		err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM survey_responses WHERE account_id=$1 AND survey_id=$2 AND respondent_token=$3`, f.account, survey, token.String()).Scan(&count)
		if err != nil || count != 1 {
			t.Fatalf("stored responses=%d error=%v", count, err)
		}
		var linked bool
		err = pool.QueryRow(ctx, `SELECT response_id=$4 AND completed_at IS NOT NULL FROM survey_response_sessions WHERE account_id=$1 AND survey_id=$2 AND respondent_token=$3`, f.account, survey, token, id).Scan(&linked)
		if err != nil || !linked {
			t.Fatalf("session missing saved response: %v", err)
		}
		saved, err := repo.GetResponseScoped(ctx, f.account, survey, id)
		if err != nil || len(saved.Answers) != 1 || saved.Answers[0].Value != "Respuesta" {
			t.Fatalf("original answer changed: %v", err)
		}
	}
}
