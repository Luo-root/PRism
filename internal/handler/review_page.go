package handler

import (
	"embed"
	"html/template"
	"log"

	"github.com/gin-gonic/gin"
)

//go:embed templates/review.html
var reviewHTML embed.FS

type ReviewPageHandler struct {
	tmpl *template.Template
}

type pageData struct {
	Error   string
	Success string
	Owner   string
	Repo    string
	Number  string
}

func NewReviewPageHandler() *ReviewPageHandler {
	tmpl := template.Must(template.ParseFS(reviewHTML, "templates/review.html"))
	return &ReviewPageHandler{tmpl: tmpl}
}

func (h *ReviewPageHandler) ServePage(c *gin.Context) {
	data := pageData{
		Error:   c.Query("error"),
		Success: c.Query("success"),
		Owner:   c.Query("owner"),
		Repo:    c.Query("repo"),
		Number:  c.Query("number"),
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.Execute(c.Writer, data); err != nil {
		log.Printf("执行审查页面模板失败: %v", err)
	}
}
