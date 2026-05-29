package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"testing"
)

// ========== 签名验证测试 ==========

func TestVerifySignature_EmptySecret(t *testing.T) {
	// secret 为空时不做验证，始终返回 true
	ok := VerifySignature([]byte("any body"), "sha256=any", "")
	if !ok {
		t.Error("expected true when secret is empty")
	}
}

func TestVerifySignature_EmptySignature(t *testing.T) {
	ok := VerifySignature([]byte("body"), "", "my-secret")
	if ok {
		t.Error("expected false when signature is empty but secret is set")
	}
}

func TestVerifySignature_Valid(t *testing.T) {
	secret := "test-secret"
	body := []byte(`{"action":"opened"}`)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	ok := VerifySignature(body, sig, secret)
	if !ok {
		t.Error("expected valid signature to pass")
	}
}

func TestVerifySignature_Invalid(t *testing.T) {
	body := []byte(`{"action":"opened"}`)
	ok := VerifySignature(body, "sha256=deadbeefdeadbeefdeadbeef", "my-secret")
	if ok {
		t.Error("expected invalid signature to fail")
	}
}

func TestVerifySignature_MalformedFormat(t *testing.T) {
	cases := []string{
		"",
		"sha256",
		"md5=abc",
		"nocolon",
	}
	body := []byte("test")
	for _, sig := range cases {
		if VerifySignature(body, sig, "secret") {
			t.Errorf("expected false for malformed signature: %q", sig)
		}
	}
}

// ========== 事件解析测试 ==========

func TestParseEvent(t *testing.T) {
	r := httptest.NewRequest("POST", "/webhook", nil)
	r.Header.Set("X-GitHub-Event", "pull_request")

	event := ParseEvent(r)
	if event != EventPullRequest {
		t.Errorf("expected pull_request, got %s", event)
	}
}

func TestParseEvent_Other(t *testing.T) {
	r := httptest.NewRequest("POST", "/webhook", nil)
	r.Header.Set("X-GitHub-Event", "push")

	event := ParseEvent(r)
	if event == EventPullRequest {
		t.Error("push event should not be pull_request")
	}
}

// ========== Action 判断测试 ==========

func TestAction_ShouldTriggerReview(t *testing.T) {
	tests := []struct {
		action Action
		want   bool
	}{
		{ActionOpened, true},
		{ActionSynchronize, true},
		{ActionClosed, false},
		{ActionReopened, false},
		{ActionEdited, false},
		{ActionReadyForReview, false},
		{"unknown", false},
	}

	for _, tt := range tests {
		got := tt.action.ShouldTriggerReview()
		if got != tt.want {
			t.Errorf("Action(%s).ShouldTriggerReview() = %v, want %v", tt.action, got, tt.want)
		}
	}
}

func TestAction_ShouldTrackState(t *testing.T) {
	tests := []struct {
		action Action
		want   bool
	}{
		{ActionClosed, true},
		{ActionReopened, true},
		{ActionEdited, true},
		{ActionReadyForReview, true},
		{ActionOpened, false},
		{ActionSynchronize, false},
	}

	for _, tt := range tests {
		got := tt.action.ShouldTrackState()
		if got != tt.want {
			t.Errorf("Action(%s).ShouldTrackState() = %v, want %v", tt.action, got, tt.want)
		}
	}
}

// ========== Payload 解析测试 ==========

func TestDecodePayload_Success(t *testing.T) {
	body := `{
		"action": "opened",
		"pull_request": {
			"number": 42,
			"title": "Add feature",
			"html_url": "https://github.com/owner/repo/pull/42",
			"state": "open",
			"draft": false,
			"user": {"login": "dev"}
		},
		"repository": {"full_name": "owner/repo"},
		"sender": {"login": "dev"}
	}`

	req := httptest.NewRequest("POST", "/webhook", bytes.NewBufferString(body))
	p, err := DecodePayload(req, "") // 空 secret = 跳过验签
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if p.Action != ActionOpened {
		t.Errorf("action = %s, want opened", p.Action)
	}
	if p.PullRequest.Number != 42 {
		t.Errorf("pr number = %d, want 42", p.PullRequest.Number)
	}
	if p.PullRequest.Draft {
		t.Error("expected draft=false")
	}
	if p.Repository.FullName != "owner/repo" {
		t.Errorf("full_name = %s, want owner/repo", p.Repository.FullName)
	}
}

func TestDecodePayload_WithSignature(t *testing.T) {
	body := `{"action":"opened","pull_request":{"number":1},"repository":{"full_name":"a/b"}}`
	secret := "my-secret"

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest("POST", "/webhook", bytes.NewBufferString(body))
	req.Header.Set("X-Hub-Signature-256", sig)

	p, err := DecodePayload(req, secret)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.PullRequest.Number != 1 {
		t.Errorf("number = %d, want 1", p.PullRequest.Number)
	}
}

func TestDecodePayload_BadSignature(t *testing.T) {
	body := `{"action":"opened"}`
	req := httptest.NewRequest("POST", "/webhook", bytes.NewBufferString(body))
	req.Header.Set("X-Hub-Signature-256", "sha256=invalid")

	_, err := DecodePayload(req, "real-secret")
	if err == nil {
		t.Error("expected error for bad signature")
	}
}

func TestDecodePayload_InvalidJSON(t *testing.T) {
	req := httptest.NewRequest("POST", "/webhook", bytes.NewBufferString("{bad json}"))
	_, err := DecodePayload(req, "")
	if err == nil {
		t.Error("expected error for invalid json")
	}
}

// ========== ExtractPRKey 测试 ==========

func TestExtractPRKey_Success(t *testing.T) {
	p := &Payload{
		PullRequest: PullRequestData{Number: 99, HTMLURL: "https://github.com/o/r/pull/99"},
		Repository:  RepositoryData{FullName: "owner/repo"},
	}

	key, err := ExtractPRKey(p)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if key.Owner != "owner" || key.Repo != "repo" || key.Number != 99 {
		t.Errorf("key = %+v, want owner/repo#99", key)
	}
}

func TestExtractPRKey_MissingFullName(t *testing.T) {
	p := &Payload{
		PullRequest: PullRequestData{Number: 1},
		Repository:  RepositoryData{FullName: ""},
	}
	_, err := ExtractPRKey(p)
	if err == nil {
		t.Error("expected error for empty full_name")
	}
}

func TestExtractPRKey_InvalidFullName(t *testing.T) {
	p := &Payload{
		PullRequest: PullRequestData{Number: 1},
		Repository:  RepositoryData{FullName: "no-slash"},
	}
	_, err := ExtractPRKey(p)
	if err == nil {
		t.Error("expected error for full_name without slash")
	}
}

func TestExtractPRKey_MissingNumber(t *testing.T) {
	p := &Payload{
		PullRequest: PullRequestData{Number: 0},
		Repository:  RepositoryData{FullName: "a/b"},
	}
	_, err := ExtractPRKey(p)
	if err == nil {
		t.Error("expected error for zero PR number")
	}
}
