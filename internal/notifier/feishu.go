package notifier

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/luo-root/prism/internal/config"
)

type FeishuNotifier struct {
	webhooks []config.FeishuWebhookConfig
}

type TextMessage struct {
	MsgType string `json:"msg_type"`
	Content struct {
		Text string `json:"text"`
	} `json:"content"`
	Timestamp string `json:"timestamp,omitempty"`
	Sign      string `json:"sign,omitempty"`
}

func NewFeishuNotifier(cfg *config.Config) *FeishuNotifier {
	return &FeishuNotifier{
		webhooks: cfg.FeishuWebhooks,
	}
}

func (n *FeishuNotifier) SendToAll(message string) error {
	var lastErr error

	for _, wh := range n.webhooks {
		if err := n.sendMessage(wh, message); err != nil {
			lastErr = fmt.Errorf("发送到 %s 失败: %w", wh.Name, err)
		}
		time.Sleep(100 * time.Millisecond)
	}

	return lastErr
}

func (n *FeishuNotifier) SendToByName(name string, message string) error {
	for _, wh := range n.webhooks {
		if wh.Name == name {
			return n.sendMessage(wh, message)
		}
	}
	return fmt.Errorf("未找到名为 %s 的 webhook", name)
}

func (n *FeishuNotifier) sendMessage(wh config.FeishuWebhookConfig, message string) error {
	msg := TextMessage{
		MsgType: "text",
	}
	msg.Content.Text = message

	if wh.Secret != "" {
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		sign := generateSign(timestamp, wh.Secret)
		msg.Timestamp = timestamp
		msg.Sign = sign
	}

	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("序列化消息失败: %w", err)
	}

	req, err := http.NewRequest("POST", wh.WebhookURL, bytes.NewBuffer(body))
	if err != nil {
		return fmt.Errorf("创建请求失败: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("发送请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP 错误: %d", resp.StatusCode)
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("解析响应失败: %w", err)
	}

	if code, ok := result["code"].(float64); ok && code != 0 {
		return fmt.Errorf("飞书 API 错误: %v", result["msg"])
	}

	return nil
}

func generateSign(timestamp string, secret string) string {
	stringToSign := timestamp + "\n" + secret

	// 正确：secret 作为密钥，stringToSign 作为消息
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stringToSign))
	signature := mac.Sum(nil)

	return base64.StdEncoding.EncodeToString(signature)
}
