package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

func TestSurveySubmissionErrorTargetsPublishedQuestionOnly(t *testing.T) {
	id := uuid.New()
	questions := []*domain.SurveyQuestion{{ID: id, Type: "multiple_choice", Title: "Utilidad", Required: true}}
	invalid := service.ValidateSurveyAnswers(questions, []domain.SurveyAnswer{{QuestionID: id, Value: "[]"}})
	foreign := service.ValidateSurveyAnswers(questions, []domain.SurveyAnswer{{QuestionID: uuid.New(), Value: "[]"}})
	for _, test := range []struct {
		name       string
		err        error
		status     int
		questionID string
	}{
		{"question", fmt.Errorf("wrapped: %w", invalid), 400, id.String()},
		{"foreign", foreign, 400, ""},
		{"conflict", repository.ErrSurveySessionAlreadyAnswered, 409, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := fiber.New()
			app.Post("/", func(c *fiber.Ctx) error { return surveySubmissionError(c, test.err) })
			res, err := app.Test(httptest.NewRequest("POST", "/", nil))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var body map[string]string
			if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != test.status || body["question_id"] != test.questionID || body["error"] == "" {
				t.Errorf("status=%d body=%+v", res.StatusCode, body)
			}
		})
	}
}
