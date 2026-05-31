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
	EventStart    EventType = "start"
	EventStatus   EventType = "status"
	EventChunk    EventType = "chunk"
	EventToolCall EventType = "tool_call"
	EventError    EventType = "error"
	EventDone     EventType = "done"
)

type Event struct {
	Type      EventType `json:"type"`
	Content   string    `json:"content,omitempty"`
	Status    Status    `json:"status,omitempty"`
	StartedAt int64     `json:"started_at,omitempty"` // unix millis, only on EventStart
	Time      time.Time `json:"time"`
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
	CreatedAt   time.Time
	completedAt time.Time
	events      []Event
	Done        chan struct{}
	subscribers []chan Event
}

func newReviewTask(id, prURL, repo string, number int) *ReviewTask {
	now := time.Now()
	return &ReviewTask{
		ID:        id,
		PRURL:     prURL,
		Repo:      repo,
		Number:    number,
		Status:    StatusPending,
		CreatedAt: now,
		Done:      make(chan struct{}),
	}
}

func (t *ReviewTask) emitEvent(evt Event) {
	evt.Time = time.Now()
	t.events = append(t.events, evt)
	for _, ch := range t.subscribers {
		select {
		case ch <- evt:
		default:
		}
	}
}

func (t *ReviewTask) SetStatus(s Status) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.Status == StatusCompleted || t.Status == StatusFailed {
		return // 任务已终结，忽略后续状态更新
	}

	t.Status = s
	t.emitEvent(Event{Type: EventStatus, Status: s})
}

func (t *ReviewTask) AppendChunk(content string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.Status == StatusCompleted || t.Status == StatusFailed {
		return // 任务已终结，忽略后续内容追加
	}

	t.emitEvent(Event{Type: EventChunk, Content: content})
}

func (t *ReviewTask) EmitToolCall(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.Status == StatusCompleted || t.Status == StatusFailed {
		return // 任务已终结，忽略后续工具调用
	}

	t.emitEvent(Event{Type: EventToolCall, Content: name})
}

func (t *ReviewTask) Fail(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.Status == StatusCompleted || t.Status == StatusFailed {
		return
	}

	t.Status = StatusFailed
	t.completedAt = time.Now() // 记录完成时间
	t.emitEvent(Event{Type: EventError, Content: err.Error()})
	close(t.Done)
}

func (t *ReviewTask) Complete() {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.Status == StatusCompleted || t.Status == StatusFailed {
		return
	}

	t.Status = StatusCompleted
	t.completedAt = time.Now() // 记录完成时间
	t.emitEvent(Event{Type: EventDone})
	close(t.Done)
}

func (t *ReviewTask) Subscribe() (<-chan Event, func()) {
	t.mu.Lock()

	// 快速快照：在锁内复制事件切片，减少持锁时间
	snapshot := make([]Event, len(t.events))
	copy(snapshot, t.events)

	bufSize := len(snapshot) + 256
	ch := make(chan Event, bufSize)
	t.subscribers = append(t.subscribers, ch)
	createdAt := t.CreatedAt

	t.mu.Unlock() // 释放锁，允许其他 goroutine 继续写入或更新状态

	// 不持锁重放历史事件
	ch <- Event{
		Type:      EventStart,
		StartedAt: createdAt.UnixMilli(),
		Time:      time.Now(),
	}

	for _, evt := range snapshot {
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

// CompletedAt 安全获取任务完成时间
func (t *ReviewTask) CompletedAt() time.Time {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.completedAt
}

// CloseAllSubscribers 关闭所有订阅者并清理切片，供 TaskManager 调用
func (t *ReviewTask) CloseAllSubscribers() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, ch := range t.subscribers {
		close(ch)
	}
	t.subscribers = nil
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

func Key(owner, repo string, number int) string {
	return fmt.Sprintf("%s/%s/%d", owner, repo, number)
}

func (m *TaskManager) GetOrCreate(owner, repo string, number int, prURL string) (*ReviewTask, bool) {
	key := Key(owner, repo, number)
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, exists := m.tasks[key]
	if exists && !existing.IsDone() {
		return existing, false
	}

	// 覆盖前清理旧任务的订阅者，防止 Channel 和 Goroutine 泄漏
	if exists {
		existing.mu.Lock()
		for _, ch := range existing.subscribers {
			close(ch)
		}
		existing.subscribers = nil
		existing.mu.Unlock()
	}

	task := newReviewTask(key, prURL, fmt.Sprintf("%s/%s", owner, repo), number)
	m.tasks[key] = task
	return task, true
}

func (m *TaskManager) Get(owner, repo string, number int) *ReviewTask {
	key := Key(owner, repo, number)
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.tasks[key]
}

// CleanupBefore 清理指定时间之前完成的任务
func (m *TaskManager) CleanupBefore(cutoff time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for key, task := range m.tasks {
		// 使用封装的方法安全判断
		if task.IsDone() && !task.CompletedAt().IsZero() && task.CompletedAt().Before(cutoff) {
			// 调用任务自身的清理方法，避免跨层级加锁
			task.CloseAllSubscribers()
			delete(m.tasks, key)
		}
	}
}

// CleanupCompleted 清理所有已完成的任务
func (m *TaskManager) CleanupCompleted() {
	m.CleanupBefore(time.Now())
}
