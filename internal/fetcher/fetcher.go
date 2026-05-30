package fetcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ============================================================================
// 数据结构
// ============================================================================

// PRContext 预取的 PR 完整上下文
type PRContext struct {
	// 基本信息
	Title       string
	Description string
	Author      string
	BaseBranch  string
	HeadBranch  string
	State       string
	Draft       bool

	// 文件变更
	ChangedFiles []ChangedFile
	TotalAdded   int
	TotalDeleted int

	// 提交历史
	Commits []CommitInfo
}

// ChangedFile 单个文件的变更信息
type ChangedFile struct {
	Filename  string `json:"filename"`
	Status    string `json:"status"` // added, removed, modified, renamed, copied
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch"` // diff 内容（仅该文件）
}

// CommitInfo 提交信息
type CommitInfo struct {
	SHA     string
	Message string
	Author  string
	Date    string
}

// ============================================================================
// GitHub API 响应结构（仅含我们需要的字段）
// ============================================================================

type prResponse struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	State string `json:"state"`
	Draft bool   `json:"draft"`
	User  struct {
		Login string `json:"login"`
	} `json:"user"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Head struct {
		Ref string `json:"ref"`
	} `json:"head"`
}

type commitResponse struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
		Author  struct {
			Name string `json:"name"`
			Date string `json:"date"`
		} `json:"author"`
	} `json:"commit"`
}

// ============================================================================
// Fetcher
// ============================================================================

// Fetcher 通过 GitHub API 预取 PR 上下文
type Fetcher struct {
	token      string
	httpClient *http.Client
}

// NewFetcher 创建 Fetcher
func NewFetcher(token string) *Fetcher {
	return &Fetcher{
		token: token,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Fetch 获取 PR 的完整上下文
func (f *Fetcher) Fetch(ctx context.Context, owner, repo string, number int) (*PRContext, error) {
	prCtx := &PRContext{}

	// 并发拉取三类数据
	type result struct {
		name string
		err  error
	}

	errCh := make(chan result, 3)

	// 1. PR 元数据
	go func() {
		err := f.fetchPRMeta(ctx, owner, repo, number, prCtx)
		errCh <- result{"pr_meta", err}
	}()

	// 2. 文件变更 + diff
	go func() {
		files, added, deleted, err := f.fetchFiles(ctx, owner, repo, number)
		if err == nil {
			prCtx.ChangedFiles = files
			prCtx.TotalAdded = added
			prCtx.TotalDeleted = deleted
		}
		errCh <- result{"files", err}
	}()

	// 3. 提交历史
	go func() {
		commits, err := f.fetchCommits(ctx, owner, repo, number)
		if err == nil {
			prCtx.Commits = commits
		}
		errCh <- result{"commits", err}
	}()

	for i := 0; i < 3; i++ {
		r := <-errCh
		if r.err != nil {
			return nil, fmt.Errorf("fetch %s failed: %w", r.name, r.err)
		}
	}

	return prCtx, nil
}

// fetchPRMeta 拉取 PR 标题、描述、分支信息
func (f *Fetcher) fetchPRMeta(ctx context.Context, owner, repo string, number int, dst *PRContext) error {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/pulls/%d", owner, repo, number)

	var resp prResponse
	if err := f.doGitHubGet(ctx, url, &resp); err != nil {
		return err
	}

	dst.Title = resp.Title
	dst.Description = resp.Body
	dst.Author = resp.User.Login
	dst.BaseBranch = resp.Base.Ref
	dst.HeadBranch = resp.Head.Ref
	dst.State = resp.State
	dst.Draft = resp.Draft
	return nil
}

// fetchFiles 拉取变更文件列表及每个文件的 diff patch
func (f *Fetcher) fetchFiles(ctx context.Context, owner, repo string, number int) ([]ChangedFile, int, int, error) {
	// per_page=100 覆盖绝大多数 PR，超出的截断
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/pulls/%d/files?per_page=100", owner, repo, number)

	var files []ChangedFile
	if err := f.doGitHubGet(ctx, url, &files); err != nil {
		return nil, 0, 0, err
	}

	// 计算总变更量
	var totalAdded, totalDeleted int
	for _, file := range files {
		totalAdded += file.Additions
		totalDeleted += file.Deletions
	}

	return files, totalAdded, totalDeleted, nil
}

// fetchCommits 拉取提交历史
func (f *Fetcher) fetchCommits(ctx context.Context, owner, repo string, number int) ([]CommitInfo, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/pulls/%d/commits?per_page=50", owner, repo, number)

	var commits []commitResponse
	if err := f.doGitHubGet(ctx, url, &commits); err != nil {
		return nil, err
	}

	commitInfos := make([]CommitInfo, 0, len(commits))
	for _, c := range commits {
		msg := c.Commit.Message
		// 只取第一行作为摘要，避免超长 commit message
		if idx := strings.IndexByte(msg, '\n'); idx > 0 {
			msg = msg[:idx]
		}

		sha := c.SHA
		if len(sha) > 8 {
			sha = sha[:8]
		}

		commitInfos = append(commitInfos, CommitInfo{
			SHA:     sha,
			Message: msg,
			Author:  c.Commit.Author.Name,
			Date:    c.Commit.Author.Date,
		})
	}

	return commitInfos, nil
}

// doGitHubGet 发送带 Token 认证的 GET 请求并解析 JSON
func (f *Fetcher) doGitHubGet(ctx context.Context, url string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("GitHub API %d: %s", resp.StatusCode, string(body))
	}

	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		return fmt.Errorf("decoding response: %w", err)
	}

	return nil
}
