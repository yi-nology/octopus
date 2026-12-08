package domain

import (
	"errors"
	"time"
)

type JobStatus string

const (
	JobPending    JobStatus = "pending"
	JobProcessing JobStatus = "processing"
	JobSucceeded  JobStatus = "succeeded"
	JobFailed     JobStatus = "failed"
	JobCanceled   JobStatus = "canceled"
)

type AttemptStatus string

const (
	AttemptSuccess AttemptStatus = "success"
	AttemptFailed  AttemptStatus = "failed"
)

type Payload struct {
	Content  string         `json:"content"`
	Format   string         `json:"format"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

type Job struct {
	ID               uint64
	PublicID         string
	OwnerID          string
	ChannelID        uint64
	TemplateID       *uint64
	IdempotencyKey   string
	Status           JobStatus
	Payload          Payload
	AttemptCount     int
	MaxAttempts      int
	NextAttemptAt    time.Time
	LastErrorCode    string
	LastErrorMessage string
	StartedAt        *time.Time
	FinishedAt       *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

var ErrInvalidTransition = errors.New("invalid job state transition")

func NewJob(publicID, ownerID string, channelID uint64, idempotencyKey string, payload Payload, maxAttempts int, now time.Time) *Job {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	return &Job{
		PublicID: publicID, OwnerID: ownerID, ChannelID: channelID, IdempotencyKey: idempotencyKey,
		Status: JobPending, Payload: payload, MaxAttempts: maxAttempts,
		NextAttemptAt: now, CreatedAt: now, UpdatedAt: now,
	}
}

func (j *Job) MarkProcessing(now time.Time) error {
	if j.Status != JobPending {
		return ErrInvalidTransition
	}
	j.Status = JobProcessing
	j.AttemptCount++
	j.StartedAt = &now
	j.UpdatedAt = now
	return nil
}

func (j *Job) Succeed(now time.Time) error {
	if j.Status != JobProcessing {
		return ErrInvalidTransition
	}
	j.Status = JobSucceeded
	j.FinishedAt = &now
	j.UpdatedAt = now
	j.LastErrorCode = ""
	j.LastErrorMessage = ""
	return nil
}

func (j *Job) Fail(now time.Time, code, message string) error {
	if j.Status != JobProcessing {
		return ErrInvalidTransition
	}
	j.Status = JobFailed
	j.FinishedAt = &now
	j.UpdatedAt = now
	j.LastErrorCode = code
	j.LastErrorMessage = message
	return nil
}

func (j *Job) ScheduleRetry(next time.Time, code, message string, now time.Time) error {
	if j.Status != JobProcessing {
		return ErrInvalidTransition
	}
	j.Status = JobPending
	j.NextAttemptAt = next
	j.LastErrorCode = code
	j.LastErrorMessage = message
	j.StartedAt = nil
	j.UpdatedAt = now
	return nil
}

type Attempt struct {
	ID              uint64
	JobID           uint64
	AttemptNo       int
	Status          AttemptStatus
	HTTPStatus      *int
	DurationMS      int
	ResponseExcerpt string
	ErrorCode       string
	ErrorMessage    string
	StartedAt       time.Time
	FinishedAt      *time.Time
}

func NewAttempt(jobID uint64, attemptNo int, status AttemptStatus, httpStatus int, durationMS int,
	excerpt, code, message string, started, finished time.Time) *Attempt {
	var hs *int
	if httpStatus > 0 {
		hs = &httpStatus
	}
	return &Attempt{
		JobID: jobID, AttemptNo: attemptNo, Status: status, HTTPStatus: hs,
		DurationMS: durationMS, ResponseExcerpt: excerpt, ErrorCode: code, ErrorMessage: message,
		StartedAt: started, FinishedAt: &finished,
	}
}
