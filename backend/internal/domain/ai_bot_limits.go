package domain

import "github.com/google/uuid"

// The account cap includes all private calls. Each window is independent:
// the rolling per-chat window spans ten minutes, not one.
type AIBotLimits struct {
	Revision       int64 `json:"revision"`
	AccountDaily   int   `json:"account_daily"`
	PrivateDaily   int   `json:"private_daily"`
	AccountMinute  int   `json:"account_minute"`
	PrivateMinute  int   `json:"private_minute"`
	ChatTenMinutes int   `json:"chat_ten_minutes"`
}

func DefaultAIBotLimits() AIBotLimits {
	return AIBotLimits{AccountDaily: AIBotAccountDaily, PrivateDaily: AIBotTrialsDaily,
		AccountMinute: 20, PrivateMinute: 5, ChatTenMinutes: 8}
}

// Only an existing publication may be edited without a new activation.
// Its identity and previous allowance protect concurrent operator edits.
type AIPublicationLimit struct {
	BotID         uuid.UUID `json:"bot_id"`
	PublicationID uuid.UUID `json:"publication_id"`
	Previous      int       `json:"previous_daily_limit"`
	Daily         int       `json:"daily_limit"`
}

func (l AIBotLimits) Valid(agent *AIPublicationLimit) bool {
	return l.Revision >= 0 &&
		l.PrivateDaily >= 1 && l.PrivateDaily <= l.AccountDaily && l.AccountDaily <= AIBotMaxDaily &&
		l.PrivateMinute >= 1 && l.PrivateMinute <= l.AccountMinute && l.AccountMinute <= AIBotMaxRate &&
		l.ChatTenMinutes >= 1 && l.ChatTenMinutes <= AIBotMaxRate &&
		(agent == nil || agent.BotID != uuid.Nil && agent.PublicationID != uuid.Nil &&
			agent.Previous >= 1 && agent.Previous <= AIBotMaxDaily && agent.Daily >= 1 && agent.Daily <= l.AccountDaily)
}
