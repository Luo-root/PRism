package notifier

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/luo-root/prism/internal/config"
)

func createMockFeishuServer(t *testing.T, expectSignature bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("期望 POST 请求，实际是 %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		contentType := r.Header.Get("Content-Type")
		if contentType != "application/json" {
			t.Errorf("期望 Content-Type application/json，实际是 %s", contentType)
		}

		var msg map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Errorf("解析请求体失败: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		if msg["msg_type"] != "text" {
			t.Errorf("期望 msg_type=text，实际是 %v", msg["msg_type"])
		}

		content, ok := msg["content"].(map[string]interface{})
		if !ok {
			t.Error("content 格式错误")
		} else if content["text"] == "" {
			t.Error("消息文本为空")
		}

		if expectSignature {
			timestamp, hasTimestamp := msg["timestamp"]
			sign, hasSign := msg["sign"]

			if !hasTimestamp || timestamp == "" {
				t.Error("缺少 timestamp 字段")
			}
			if !hasSign || sign == "" {
				t.Error("缺少 sign 字段")
			}
		}

		response := map[string]interface{}{
			"code": 0,
			"msg":  "success",
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
}

func createMockFeishuServerError(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]interface{}{
			"code": 99999,
			"msg":  "internal error",
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(response)
	}))
}

func TestNewFeishuNotifier(t *testing.T) {
	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: "http://example.com/hook1"},
			{Name: "team-b", WebhookURL: "http://example.com/hook2", Secret: "secret123"},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	if notifier == nil {
		t.Fatal("FeishuNotifier 不应为 nil")
	}

	if len(notifier.webhooks) != 2 {
		t.Errorf("应该有 2 个 webhook，实际 %d", len(notifier.webhooks))
	}
}

func TestSendToAll_Success(t *testing.T) {
	server1 := createMockFeishuServer(t, false)
	defer server1.Close()

	server2 := createMockFeishuServer(t, true)
	defer server2.Close()

	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: server1.URL},
			{Name: "team-b", WebhookURL: server2.URL, Secret: "test-secret"},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToAll("测试消息")
	if err != nil {
		t.Fatalf("SendToAll 失败: %v", err)
	}
}

func TestSendToAll_PartialFailure(t *testing.T) {
	server1 := createMockFeishuServer(t, false)
	defer server1.Close()

	server2 := createMockFeishuServerError(t)
	defer server2.Close()

	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: server1.URL},
			{Name: "team-b", WebhookURL: server2.URL},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToAll("测试消息")
	if err == nil {
		t.Error("期望部分失败，但得到 nil")
	}
}

func TestSendToByName_Success(t *testing.T) {
	server := createMockFeishuServer(t, false)
	defer server.Close()

	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: server.URL},
			{Name: "team-b", WebhookURL: "http://invalid-url"},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToByName("team-a", "测试消息")
	if err != nil {
		t.Fatalf("SendToByName 失败: %v", err)
	}
}

func TestSendToByName_NotFound(t *testing.T) {
	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: "http://example.com"},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToByName("nonexistent", "测试消息")
	if err == nil {
		t.Error("期望错误，但得到 nil")
	}

	expectedMsg := "未找到名为 nonexistent 的 webhook"
	if err.Error() != expectedMsg {
		t.Errorf("错误信息不匹配: 期望 '%s', 实际 '%s'", expectedMsg, err.Error())
	}
}

func TestSendMessage_WithSignature(t *testing.T) {
	server := createMockFeishuServer(t, true)
	defer server.Close()

	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: server.URL, Secret: "my-secret"},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToAll("带签名的消息")
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}
}

func TestSendMessage_WithoutSignature(t *testing.T) {
	server := createMockFeishuServer(t, false)
	defer server.Close()

	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: server.URL},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToAll("不带签名的消息")
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}
}

func TestSendMessage_APIError(t *testing.T) {
	server := createMockFeishuServerError(t)
	defer server.Close()

	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: server.URL},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToAll("测试消息")
	if err == nil {
		t.Error("期望 API 错误，但得到 nil")
	}

	if err != nil && err.Error() == "" {
		t.Error("错误信息不应为空")
	}
}

func TestSendMessage_InvalidURL(t *testing.T) {
	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: "http://invalid-url-that-does-not-exist.local"},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToAll("测试消息")
	if err == nil {
		t.Error("期望连接错误，但得到 nil")
	}
}

func TestTextMessage_Structure(t *testing.T) {
	msg := TextMessage{
		MsgType: "text",
	}
	msg.Content.Text = "Hello, World!"

	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}

	if result["msg_type"] != "text" {
		t.Errorf("msg_type 不匹配: 期望 text, 实际 %v", result["msg_type"])
	}

	content, ok := result["content"].(map[string]interface{})
	if !ok {
		t.Fatal("content 格式错误")
	}

	if content["text"] != "Hello, World!" {
		t.Errorf("文本内容不匹配: 期望 'Hello, World!', 实际 %v", content["text"])
	}
}

func TestTextMessage_WithSignature(t *testing.T) {
	msg := TextMessage{
		MsgType:   "text",
		Timestamp: "1234567890",
		Sign:      "test-signature-base64",
	}
	msg.Content.Text = "Hello with signature"

	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}

	if result["timestamp"] != "1234567890" {
		t.Errorf("timestamp 不匹配: 期望 1234567890, 实际 %v", result["timestamp"])
	}

	if result["sign"] != "test-signature-base64" {
		t.Errorf("sign 不匹配: 期望 test-signature-base64, 实际 %v", result["sign"])
	}
}

func TestEmptyWebhookList(t *testing.T) {
	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToAll("测试消息")
	if err != nil {
		t.Errorf("空列表应该返回 nil，实际 %v", err)
	}
}

func TestMultipleWebhooks_AllSuccess(t *testing.T) {
	var callCount int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		response := map[string]interface{}{"code": 0, "msg": "success"}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	cfg := &config.Config{
		FeishuWebhooks: []config.FeishuWebhookConfig{
			{Name: "team-a", WebhookURL: server.URL},
			{Name: "team-b", WebhookURL: server.URL},
			{Name: "team-c", WebhookURL: server.URL},
		},
	}

	notifier := NewFeishuNotifier(cfg)

	err := notifier.SendToAll("测试消息")
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}

	if callCount != 3 {
		t.Errorf("应该调用 3 次，实际 %d 次", callCount)
	}
}
