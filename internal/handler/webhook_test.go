package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/webhook"
)

func init() {
	gin.SetMode(gin.ReleaseMode)
}

// setupRouter 创建测试用的 Gin 引擎
func setupRouter(cfg *config.Config, queue chan webhook.PRKey) *gin.Engine {
	r := gin.New()
	h := NewWebhookHandler(cfg, queue)
	r.POST("/webhook/github", h.HandleGitHub)
	return r
}

func TestWebhook_IgnoreNonPREvent(t *testing.T) {
	queue := make(chan webhook.PRKey, 1)
	r := setupRouter(&config.Config{}, queue)

	body := `{"action":"push"}`
	req := httptest.NewRequest(http.MethodPost, "/webhook/github", bytes.NewBufferString(body))
	req.Header.Set("X-GitHub-Event", "push")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("ignored")) {
		t.Errorf("expected 'ignored' in response, got %s", w.Body.String())
	}
}

func TestWebhook_TriggerReview(t *testing.T) {
	queue := make(chan webhook.PRKey, 1)
	r := setupRouter(&config.Config{}, queue)

	body := `{
		"action": "opened",
		"pull_request": {
			"number": 42,
			"title": "New feature",
			"html_url": "https://github.com/luo-root/pulse/pull/42",
			"state": "open",
			"draft": false,
			"user": {"login": "dev"}
		},
		"repository": {"full_name": "luo-root/pulse"},
		"sender": {"login": "dev"}
	}`

	req := httptest.NewRequest(http.MethodPost, "/webhook/github", bytes.NewBufferString(body))
	req.Header.Set("X-GitHub-Event", "pull_request")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("queued")) {
		t.Errorf("expected 'queued' in response, got %s", w.Body.String())
	}

	// 验证 PR 进入了队列
	select {
	case key := <-queue:
		if key.Number != 42 {
			t.Errorf("queue key.Number = %d, want 42", key.Number)
		}
		if key.Owner != "luo-root" || key.Repo != "pulse" {
			t.Errorf("queue key = %s/%s, want luo-root/pulse", key.Owner, key.Repo)
		}
	default:
		t.Error("queue is empty, expected PR key in queue")
	}
}

func TestWebhook_IgnoresDraftPR(t *testing.T) {
	queue := make(chan webhook.PRKey, 1)
	r := setupRouter(&config.Config{}, queue)

	body := `{
		"action": "opened",
		"pull_request": {
			"number": 1,
			"html_url": "https://github.com/o/r/pull/1",
			"draft": true,
			"user": {"login": "dev"}
		},
		"repository": {"full_name": "o/r"}
	}`

	req := httptest.NewRequest(http.MethodPost, "/webhook/github", bytes.NewBufferString(body))
	req.Header.Set("X-GitHub-Event", "pull_request")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("ignored")) {
		t.Errorf("draft PR should be ignored, got %s", w.Body.String())
	}

	// 队列应为空
	if len(queue) != 0 {
		t.Error("draft PR should not enter review queue")
	}
}

func TestWebhook_TrackStateChange(t *testing.T) {
	queue := make(chan webhook.PRKey, 1)
	r := setupRouter(&config.Config{}, queue)

	body := `{
		"action": "closed",
		"pull_request": {
			"number": 10,
			"html_url": "https://github.com/o/r/pull/10",
			"user": {"login": "dev"}
		},
		"repository": {"full_name": "o/r"}
	}`

	req := httptest.NewRequest(http.MethodPost, "/webhook/github", bytes.NewBufferString(body))
	req.Header.Set("X-GitHub-Event", "pull_request")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("tracked")) {
		t.Errorf("expected 'tracked', got %s", w.Body.String())
	}
}

func TestWebhook_SynchronizeAction(t *testing.T) {
	queue := make(chan webhook.PRKey, 1)
	r := setupRouter(&config.Config{}, queue)

	body := `{
		"action": "synchronize",
		"pull_request": {
			"number": 7,
			"html_url": "https://github.com/o/r/pull/7",
			"draft": false,
			"user": {"login": "dev"}
		},
		"repository": {"full_name": "o/r"}
	}`

	req := httptest.NewRequest(http.MethodPost, "/webhook/github", bytes.NewBufferString(body))
	req.Header.Set("X-GitHub-Event", "pull_request")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("queued")) {
		t.Errorf("synchronize should trigger review, got %s", w.Body.String())
	}
}

func TestWebhook_QueueFull(t *testing.T) {
	// 队列容量为 0，模拟满载
	queue := make(chan webhook.PRKey, 0)
	r := setupRouter(&config.Config{}, queue)

	body := `{
		"action": "opened",
		"pull_request": {
			"number": 1,
			"html_url": "https://github.com/o/r/pull/1",
			"user": {"login": "dev"}
		},
		"repository": {"full_name": "o/r"}
	}`

	req := httptest.NewRequest(http.MethodPost, "/webhook/github", bytes.NewBufferString(body))
	req.Header.Set("X-GitHub-Event", "pull_request")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
}

func TestWebhook_BadPayload(t *testing.T) {
	queue := make(chan webhook.PRKey, 1)
	r := setupRouter(&config.Config{}, queue)

	req := httptest.NewRequest(http.MethodPost, "/webhook/github", bytes.NewBufferString("{bad"))
	req.Header.Set("X-GitHub-Event", "pull_request")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}
