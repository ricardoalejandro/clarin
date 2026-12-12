package domain

import (
	"time"

	"github.com/google/uuid"
)

// EventBotProfile is a deliberately separate publication. Internal descriptions,
// bitácoras, participant notes and membership rules never feed the public card.
type EventBotProfile struct {
	Revision         int64                `json:"revision"`
	Enabled          bool                 `json:"enabled"`
	RegistrationOpen bool                 `json:"registration_open"`
	Description      string               `json:"description"`
	ImageURL         string               `json:"image_url"`
	Location         string               `json:"location"`
	Price            string               `json:"price"`
	Requirements     string               `json:"requirements"`
	FAQ              string               `json:"faq"`
	Timezone         string               `json:"timezone"`
	ScheduleMode     string               `json:"schedule_mode"`
	Sessions         []EventBotSession    `json:"sessions"`
	StageMap         map[string]uuid.UUID `json:"stage_map"`
}

type EventBotSession struct {
	ID        uuid.UUID  `json:"id"`
	StartsAt  time.Time  `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at,omitempty"`
	Label     string     `json:"label"`
	Capacity  int        `json:"capacity"`
	Available bool       `json:"available"` // computed for the catalog only
}

type EventBotCard struct {
	EventID      uuid.UUID         `json:"event_id"`
	Revision     int64             `json:"-"`
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	ImageURL     string            `json:"image_url,omitempty"`
	Location     string            `json:"location,omitempty"`
	Price        string            `json:"price,omitempty"`
	Requirements string            `json:"requirements,omitempty"`
	FAQ          string            `json:"faq,omitempty"`
	Timezone     string            `json:"timezone"`
	ScheduleMode string            `json:"schedule_mode"`
	CanRegister  bool              `json:"can_register"`
	Sessions     []EventBotSession `json:"sessions"`
}

// EventBotAction is constructed by the trusted chat worker. Never bind account,
// bot, contact, message or confirmation authority from an AI tool's arguments.
type EventBotAction struct {
	AccountID, BotID, ChatID, ContactID, EventID, MessageID uuid.UUID
	ExpectedRevision                                        int64
	Status, Summary                                         string
	SessionID                                               *uuid.UUID
	ExplicitConfirmation                                    bool
}

type EventBotReceipt struct {
	ParticipantID *uuid.UUID  `json:"participant_id,omitempty"`
	Status        string      `json:"status"`
	SessionIDs    []uuid.UUID `json:"session_ids"`
	Changed       bool        `json:"changed"`
}

type EventBotInterest struct {
	Summary     string     `json:"summary"`
	NextAction  string     `json:"next_action"`
	FollowupAt  *time.Time `json:"followup_at,omitempty"`
	NeedsReview bool       `json:"needs_review"`
	Paused      bool       `json:"paused"`
	CanManage   bool       `json:"can_manage"`
	CanConfirm  bool       `json:"can_confirm"`
	CanResume   bool       `json:"can_resume"`
	ChatID      *uuid.UUID `json:"chat_id,omitempty"`
	Phone       string     `json:"phone,omitempty"`
	StageID     *uuid.UUID `json:"stage_id"`

	ContactID     uuid.UUID   `json:"contact_id"`
	Name          string      `json:"name"`
	ParticipantID *uuid.UUID  `json:"participant_id,omitempty"`
	Status        string      `json:"status"`
	SessionIDs    []uuid.UUID `json:"session_ids"`
	UpdatedAt     time.Time   `json:"updated_at"`
}
