package handler

import (
	"html"
	"net/http"

	"github.com/gin-gonic/gin"
)

// ReviewPageHandler 提供手动审查的 Web 表单页面
type ReviewPageHandler struct{}

func NewReviewPageHandler() *ReviewPageHandler {
	return &ReviewPageHandler{}
}

// ServePage 处理 GET /review —— 渲染表单页面
func (h *ReviewPageHandler) ServePage(c *gin.Context) {
	errorMsg := c.Query("error")
	successMsg := c.Query("success")

	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(reviewPageHTML(errorMsg, successMsg)))
}

func reviewPageHTML(errorMsg, successMsg string) string {
	var statusBlock string
	if errorMsg != "" {
		statusBlock = `<div class="status status-error">` + html.EscapeString(errorMsg) + `</div>`
	} else if successMsg != "" {
		statusBlock = `<div class="status status-success">` + html.EscapeString(successMsg) + `</div>`
	}

	return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>PRism — 手动审查</title>
    <link rel="preconnect" href="https://fonts.font.im">
    <link href="https://fonts.font.im/css2?family=Inter:wght@400;500;600;700&family=JetBrains+Mono:wght@400;500&display=swap" rel="stylesheet">
    <style>
        :root {
            --bg: #fafafa;
            --surface: #ffffff;
            --border: #e5e5e5;
            --text: #171717;
            --text-secondary: #737373;
            --text-tertiary: #a3a3a3;
            --accent: #171717;
            --accent-hover: #404040;
            --error: #dc2626;
            --error-bg: #fef2f2;
            --error-border: #fecaca;
            --success: #16a34a;
            --success-bg: #f0fdf4;
            --success-border: #bbf7d0;
            --info: #2563eb;
            --info-bg: #eff6ff;
            --info-border: #bfdbfe;
        }

        * { margin: 0; padding: 0; box-sizing: border-box; }

        body {
            font-family: 'Inter', -apple-system, BlinkMacSystemFont, sans-serif;
            background: var(--bg);
            color: var(--text);
            line-height: 1.6;
            -webkit-font-smoothing: antialiased;
            min-height: 100vh;
            display: flex;
            align-items: center;
            justify-content: center;
            padding: 24px;
        }

        .container {
            width: 100%;
            max-width: 560px;
        }

        .brand {
            display: flex;
            align-items: center;
            gap: 8px;
            margin-bottom: 40px;
        }

        .brand-name {
            font-size: 15px;
            font-weight: 600;
            letter-spacing: -0.01em;
        }

        .brand-tag {
            font-size: 11px;
            font-weight: 500;
            color: var(--text-tertiary);
            background: var(--bg);
            border: 1px solid var(--border);
            padding: 2px 8px;
            border-radius: 999px;
        }

        h1 {
            font-size: 28px;
            font-weight: 700;
            letter-spacing: -0.03em;
            line-height: 1.2;
            margin-bottom: 8px;
        }

        .desc {
            font-size: 15px;
            color: var(--text-secondary);
            margin-bottom: 32px;
            line-height: 1.7;
        }

        .form-group {
            margin-bottom: 20px;
        }

        .form-label {
            display: block;
            font-size: 12px;
            font-weight: 600;
            text-transform: uppercase;
            letter-spacing: 0.06em;
            color: var(--text-secondary);
            margin-bottom: 8px;
        }

        .form-input {
            font-family: 'JetBrains Mono', monospace;
            font-size: 14px;
            width: 100%;
            padding: 14px 16px;
            border: 1px solid var(--border);
            border-radius: 10px;
            background: var(--surface);
            color: var(--text);
            outline: none;
            transition: border-color 0.15s ease, box-shadow 0.15s ease;
        }

        .form-input::placeholder {
            color: var(--text-tertiary);
            font-family: 'Inter', sans-serif;
            font-size: 14px;
        }

        .form-input:focus {
            border-color: var(--text-secondary);
            box-shadow: 0 0 0 3px rgba(0,0,0,0.04);
        }

        .form-hint {
            font-size: 13px;
            color: var(--text-tertiary);
            margin-top: 8px;
        }

        .form-hint code {
            font-family: 'JetBrains Mono', monospace;
            font-size: 12px;
            background: var(--bg);
            border: 1px solid var(--border);
            padding: 1px 6px;
            border-radius: 4px;
        }

        .btn {
            display: inline-flex;
            align-items: center;
            justify-content: center;
            width: 100%;
            padding: 14px 24px;
            font-family: 'Inter', sans-serif;
            font-size: 14px;
            font-weight: 600;
            color: #fff;
            background: var(--accent);
            border: none;
            border-radius: 10px;
            cursor: pointer;
            transition: background 0.15s ease, transform 0.1s ease;
            letter-spacing: 0.01em;
        }

        .btn:hover {
            background: var(--accent-hover);
        }

        .btn:active {
            transform: scale(0.98);
        }

        .btn:disabled {
            opacity: 0.5;
            cursor: not-allowed;
        }

        .status {
            padding: 12px 16px;
            border-radius: 8px;
            font-size: 14px;
            margin-bottom: 24px;
            line-height: 1.6;
        }

        .status-error {
            background: var(--error-bg);
            border: 1px solid var(--error-border);
            color: var(--error);
        }

        .status-success {
            background: var(--success-bg);
            border: 1px solid var(--success-border);
            color: var(--success);
        }

        .divider {
            margin: 32px 0;
            border: none;
            border-top: 1px solid var(--border);
        }

        .api-info {
            font-size: 13px;
            color: var(--text-tertiary);
            line-height: 1.7;
        }

        .api-info strong {
            font-weight: 600;
            color: var(--text-secondary);
        }

        .api-info code {
            font-family: 'JetBrains Mono', monospace;
            font-size: 12px;
            background: var(--bg);
            border: 1px solid var(--border);
            padding: 2px 6px;
            border-radius: 4px;
            color: var(--text);
        }

        .api-info pre {
            font-family: 'JetBrains Mono', monospace;
            font-size: 12px;
            background: var(--bg);
            border: 1px solid var(--border);
            border-radius: 8px;
            padding: 12px 16px;
            margin-top: 8px;
            overflow-x: auto;
            line-height: 1.6;
        }

        .nav-links {
            margin-top: 24px;
            display: flex;
            gap: 16px;
            font-size: 13px;
        }

        .nav-links a {
            color: var(--info);
            text-decoration: none;
            transition: color 0.15s ease;
        }

        .nav-links a:hover {
            color: var(--text);
        }

        @media (max-width: 640px) {
            h1 { font-size: 22px; }
            .container { max-width: 100%; }
        }
    </style>
</head>
<body>
    <div class="container">
        <div class="brand">
            <span class="brand-name">PRism</span>
            <span class="brand-tag">Manual Review</span>
        </div>

        <h1>发起代码审查</h1>
        <p class="desc">粘贴 GitHub Pull Request 链接，系统将自动拉取代码变更并进行智能分析。</p>

        ` + statusBlock + `

        <form method="POST" action="/review" id="review-form">
            <div class="form-group">
                <label class="form-label" for="pr_url">PR 链接</label>
                <input
                    class="form-input"
                    type="url"
                    id="pr_url"
                    name="pr_url"
                    placeholder="https://github.com/owner/repo/pull/123"
                    required
                    autocomplete="off"
                    spellcheck="false"
                >
                <p class="form-hint">
                    支持格式: <code>https://github.com/{owner}/{repo}/pull/{number}</code>
                </p>
            </div>

            <button class="btn" type="submit" id="submit-btn">开始审查</button>
        </form>

        <hr class="divider">

        <div class="api-info">
            <strong>API 调用</strong> — 发送 POST 请求到 <code>/api/review</code>:
            <pre><code>curl -X POST /api/review \
  -H "Content-Type: application/json" \
  -d '{"pr_url": "https://github.com/org/repo/pull/42"}'</code></pre>
        </div>

        <div class="nav-links">
            <a href="/reports">查看报告</a>
            <a href="/health">健康检查</a>
        </div>
    </div>

    <script>
        document.getElementById('review-form').addEventListener('submit', function() {
            var btn = document.getElementById('submit-btn');
            btn.disabled = true;
            btn.textContent = '提交中...';
        });
    </script>
</body>
</html>`
}
