package store

import (
	"time"

	"gorm.io/gorm"
)

type ReviewStatus string

const (
	ReviewStatusPending   ReviewStatus = "pending"
	ReviewStatusRunning   ReviewStatus = "running"
	ReviewStatusCompleted ReviewStatus = "completed"
	ReviewStatusFailed    ReviewStatus = "failed"
)

type ReviewRecord struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`

	Owner  string `gorm:"size:100;not null;index" json:"owner"`
	Repo   string `gorm:"size:100;not null;index" json:"repo"`
	Number int    `gorm:"not null;index" json:"number"`
	URL    string `gorm:"size:500" json:"url"`

	Status ReviewStatus `gorm:"size:20;not null;default:'pending'" json:"status"`

	RequestPrompt  string `gorm:"type:text" json:"request_prompt"`
	ResponseResult string `gorm:"type:text" json:"response_result"`

	Error    string `gorm:"type:text" json:"error,omitempty"`
	Duration int64  `json:"duration"` // seconds

	ReviewedBy string `gorm:"size:100" json:"reviewed_by"` // AI model name
}

func (ReviewRecord) TableName() string {
	return "review_records"
}
