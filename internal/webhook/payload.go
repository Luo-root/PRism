package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Event GitHub webhook事件的类型
type Event string

const (
	EventPullRequest Event = "pull_request"
)

// Action pull_request webhook中的操作字段
// 参考: https://docs.github.com/zh/webhooks/webhook-events-and-payloads#pull_request
type Action string

const (
	// 必须触发 AI 审核的 Action
	ActionOpened      Action = "opened"      // PR 首次创建
	ActionSynchronize Action = "synchronize" // PR 分支有新 commit 推送

	// 建议记录但无需触发审核的 Action
	ActionClosed         Action = "closed"           // PR 被关闭或合并
	ActionReopened       Action = "reopened"         // 已关闭的 PR 被重新打开
	ActionEdited         Action = "edited"           // PR 标题/描述被修改
	ActionReadyForReview Action = "ready_for_review" // 从 Draft 转为 Ready
)

// Payload is the decoded GitHub webhook body.
type Payload struct {
	Action      Action          `json:"action"`
	PullRequest PullRequestData `json:"pull_request"`
	Repository  RepositoryData  `json:"repository"`
	Sender      UserData        `json:"sender"` // Webhook 标识触发者
}

// PullRequestData PullRequest的主数据
type PullRequestData struct {
	Number  int      `json:"number"`
	Title   string   `json:"title"`
	HTMLURL string   `json:"html_url"`
	State   string   `json:"state"`
	Draft   bool     `json:"draft"` // 关键：用于判断是否为草稿 PR
	User    UserData `json:"user"`
}

// RepositoryData is the repository subset.
type RepositoryData struct {
	FullName string `json:"full_name"` // "owner/repo"
}

// UserData represents a GitHub user.
type UserData struct {
	Login string `json:"login"`
}

// PRKey 唯一标识拉取请求。
type PRKey struct {
	Owner  string
	Repo   string
	Number int
	URL    string
}

// ShouldTriggerReview 判断当前 action 是否需要触发 AI 代码审查
func (a Action) ShouldTriggerReview() bool {
	return a == ActionOpened || a == ActionSynchronize
}

// ShouldTrackState 判断当前 action 是否需要记录到数据库/日志
func (a Action) ShouldTrackState() bool {
	switch a {
	case ActionClosed, ActionReopened, ActionEdited, ActionReadyForReview:
		return true
	default:
		return false
	}
}

// ParseEvent 从请求标头中提取事件类型。
func ParseEvent(r *http.Request) Event {
	return Event(r.Header.Get("X-GitHub-Event"))
}

// VerifySignature 检查HMAC-SHA256 webhook签名。
// 如果secret为空（未配置验证），则返回true。
func VerifySignature(body []byte, signature, secret string) bool {
	if secret == "" {
		return true
	}
	if signature == "" {
		return false
	}

	// sig format: "sha256=<hex>"
	parts := strings.SplitN(signature, "=", 2)
	if len(parts) != 2 || parts[0] != "sha256" {
		return false
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(parts[1]), []byte(expected))
}

// DecodePayload 读取、验证和解析webhook主体。先验签再解析
func DecodePayload(r *http.Request, secret string) (*Payload, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, fmt.Errorf("reading body: %w", err)
	}
	defer r.Body.Close()

	// 先验证签名，防止伪造请求消耗解析资源
	sig := r.Header.Get("X-Hub-Signature-256")
	if !VerifySignature(body, sig, secret) {
		return nil, fmt.Errorf("invalid webhook signature")
	}

	var p Payload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("parsing json: %w", err)
	}

	return &p, nil
}

// ExtractPRKey 将 payload 转换为 PRKey.
func ExtractPRKey(p *Payload) (*PRKey, error) {
	if p.Repository.FullName == "" {
		return nil, fmt.Errorf("missing repository.full_name")
	}

	parts := strings.SplitN(p.Repository.FullName, "/", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid full_name: %s", p.Repository.FullName)
	}

	if p.PullRequest.Number == 0 {
		return nil, fmt.Errorf("missing pull_request.number")
	}

	return &PRKey{
		Owner:  parts[0],
		Repo:   parts[1],
		Number: p.PullRequest.Number,
		URL:    p.PullRequest.HTMLURL,
	}, nil
}

// ToPrompt 生成精简 prompt（无 diff）。
// 正常路径使用 fetcher.PRContext.ToPrompt() 生成富上下文，
// 仅在预取失败时回退到此方法。
func (k *PRKey) ToPrompt() string {
	var sb strings.Builder

	sb.WriteString("## Pull Request 审查任务\n\n")
	sb.WriteString("### 基本信息\n")
	sb.WriteString(fmt.Sprintf("- **仓库**: %s/%s\n", k.Owner, k.Repo))
	sb.WriteString(fmt.Sprintf("- **PR 编号**: #%d\n", k.Number))
	sb.WriteString(fmt.Sprintf("- **PR 链接**: %s\n", k.URL))
	sb.WriteString("\n> 上下文预取失败，请使用工具获取 PR diff 和文件内容后再进行审查。\n")

	return sb.String()
}

func (k *PRKey) ToCompactString() string {
	return fmt.Sprintf("%s/%s#%d", k.Owner, k.Repo, k.Number)
}
