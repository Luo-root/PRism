package task

import (
	"fmt"
	"sync"
	"time"
)

// ============================================================================
// Types
// ============================================================================

type Status string

const (
	StatusPending   Status = "pending"
	StatusFetching  Status = "fetching"
	StatusRunning   Status = "running"
	StatusBatching  Status = "batching"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
)

type EventType string

const (
	EventStatus   EventType = "status"
	EventChunk    EventType = "chunk"
	EventToolCall EventType = "tool_call"
	EventError    EventType = "error"
	EventDone     EventType = "done"
)

type Event struct {
	Type    EventType `json:"type"`
	Content string    `json:"content,omitempty"`
	Status  Status    `json:"status,omitempty"`
	Time    time.Time `json:"time"`
}

// ============================================================================
// ReviewTask
// ============================================================================

type ReviewTask struct {
	mu          sync.RWMutex
	ID          string
	PRURL       string
	Repo        string
	Number      int
	Status      Status
	events      []Event
	Done        chan struct{}
	subscribers []chan Event
}

func newReviewTask(id, prURL, repo string, number int) *ReviewTask {
	return &ReviewTask{
		ID:     id,
		PRURL:  prURL,
		Repo:   repo,
		Number: number,
		Status: StatusPending,
		Done:   make(chan struct{}),
	}
}

// emitEvent appends an event and broadcasts to all subscribers.
// Caller MUST hold t.mu (write lock).
func (t *ReviewTask) emitEvent(evt Event) {
	evt.Time = time.Now()
	t.events = append(t.events, evt)
	for _, ch := range t.subscribers {
		select {
		case ch <- evt:
		default: // subscriber too slow, skip
		}
	}
}

func (t *ReviewTask) SetStatus(s Status) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Status = s
	t.emitEvent(Event{Type: EventStatus, Status: s})
}

func (t *ReviewTask) AppendChunk(content string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emitEvent(Event{Type: EventChunk, Content: content})
}

func (t *ReviewTask) EmitToolCall(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emitEvent(Event{Type: EventToolCall, Content: name})
}

func (t *ReviewTask) Fail(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Status = StatusFailed
	t.emitEvent(Event{Type: EventError, Content: err.Error()})
	close(t.Done)
}

func (t *ReviewTask) Complete() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Status = StatusCompleted
	t.emitEvent(Event{Type: EventDone})
	close(t.Done)
}

// Subscribe returns a channel that receives all future events.
// Existing events are replayed into the channel immediately.
// The returned func MUST be called to unsubscribe and avoid leaks.
func (t *ReviewTask) Subscribe() (<-chan Event, func()) {
	t.mu.Lock()
	defer t.mu.Unlock()

	bufSize := len(t.events) + 256
	ch := make(chan Event, bufSize)
	t.subscribers = append(t.subscribers, ch)

	// Replay all existing events
	for _, evt := range t.events {
		ch <- evt
	}

	unsubscribe := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		for i, sub := range t.subscribers {
			if sub == ch {
				t.subscribers = append(t.subscribers[:i], t.subscribers[i+1:]...)
				close(ch)
				break
			}
		}
	}
	return ch, unsubscribe
}

func (t *ReviewTask) IsDone() bool {
	select {
	case <-t.Done:
		return true
	default:
		return false
	}
}

// ============================================================================
// TaskManager
// ============================================================================

type TaskManager struct {
	mu    sync.RWMutex
	tasks map[string]*ReviewTask
}

func NewTaskManager() *TaskManager {
	return &TaskManager{tasks: make(map[string]*ReviewTask)}
}

// Key builds the canonical task key from PR identifiers.
func Key(owner, repo string, number int) string {
	return fmt.Sprintf("%s/%s/%d", owner, repo, number)
}

// GetOrCreate retrieves an existing running task or creates a new one.
// Returns (task, true) if newly created, (existingTask, false) if already running.
func (m *TaskManager) GetOrCreate(owner, repo string, number int, prURL string) (*ReviewTask, bool) {
	key := Key(owner, repo, number)
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.tasks[key]; ok && !existing.IsDone() {
		return existing, false
	}

	task := newReviewTask(key, prURL, fmt.Sprintf("%s/%s", owner, repo), number)
	m.tasks[key] = task
	return task, true
}

// Get retrieves a task by PR identifiers, or nil if not found.
func (m *TaskManager) Get(owner, repo string, number int) *ReviewTask {
	key := Key(owner, repo, number)
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.tasks[key]
}
