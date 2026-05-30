package handler

import (
	"embed"
	"html/template"
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:embed templates/review.html
var reviewPageHTML embed.FS

var reviewTmpl = template.Must(template.ParseFS(reviewPageHTML, "templates/review.html"))

// ReviewPageHandler 提供手动审查的 Web 表单页面
type ReviewPageHandler struct {
	tmpl *template.Template
}

func NewReviewPageHandler() *ReviewPageHandler {
	return &ReviewPageHandler{tmpl: reviewTmpl}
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

	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.Execute(c.Writer, data); err != nil {
		c.String(http.StatusInternalServerError, "Failed to render review page")
	}
}
