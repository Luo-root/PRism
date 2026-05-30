package handler

import (
	"embed"
	"net/http"

	"html/template"

	"github.com/gin-gonic/gin"
)

//go:embed templates/review.html
var reviewPageHTML embed.FS

// ReviewPageHandler 提供手动审查的 Web 表单页面
type ReviewPageHandler struct{}

func NewReviewPageHandler() *ReviewPageHandler {
	return &ReviewPageHandler{}
}

// ServePage 处理 GET /review —— 渲染表单页面
func (h *ReviewPageHandler) ServePage(c *gin.Context) {
	errorMsg := c.Query("error")
	successMsg := c.Query("success")

	data := struct {
		Error   string
		Success string
	}{
		Error:   errorMsg,
		Success: successMsg,
	}

	tmpl, err := template.ParseFS(reviewPageHTML, "templates/review.html")
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to load review page template")
		return
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(c.Writer, data); err != nil {
		c.String(http.StatusInternalServerError, "Failed to render review page")
	}
}
