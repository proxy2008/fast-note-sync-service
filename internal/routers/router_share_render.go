// Package routers implements HTTP route registration and handlers.
// Package routers 实现 HTTP 路由注册与处理。
package routers

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/haierkeys/fast-note-sync-service/internal/app"
	"github.com/haierkeys/fast-note-sync-service/internal/dto"
)

// shareCSP is the Content-Security-Policy applied to every server-rendered
// share document. script-src 'none' hard-blocks all script execution
// (defense-in-depth on top of bluemonday sanitization); images/media are
// allowed from the same origin (rewritten /api/share/file URLs) plus inline
// data:/blob: URIs; inline styles are permitted for authored HTML theming.
//
// shareCSP 是应用于每个服务端渲染分享文档的 Content-Security-Policy。
// script-src 'none' 硬性阻止一切脚本执行（在 bluemonday 净化之上的纵深防御）；
// 图片/媒体允许同源（改写后的 /api/share/file URL）及内联 data:/blob: URI；
// 允许内联样式以保留作者 HTML 的主题。
const shareCSP = "default-src 'none'; " +
	"img-src 'self' data: blob:; " +
	"media-src 'self' data: blob:; " +
	"style-src 'self' 'unsafe-inline'; " +
	"font-src 'self' data:; " +
	"connect-src 'self'; " +
	"base-uri 'none'; " +
	"form-action 'none'; " +
	"frame-ancestors 'none'"

// shareBaseCSS is the reading-optimized stylesheet shared by the rendered
// document. It uses a CSS-variable theme with an auto dark variant via
// prefers-color-scheme so the page needs no JavaScript.
//
// shareBaseCSS 是渲染文档共用的、面向阅读的样式表。采用 CSS 变量主题，
// 并通过 prefers-color-scheme 自动适配深色模式，页面无需任何 JavaScript。
const shareBaseCSS = `
:root{
  --bg:#ffffff; --fg:#1f2328; --muted:#57606a; --border:#d0d7de;
  --code-bg:#f6f8fa; --link:#0969da; --maxw:820px;
}
@media (prefers-color-scheme: dark){
  :root{
    --bg:#0d1117; --fg:#e6edf3; --muted:#9198a1; --border:#30363d;
    --code-bg:#161b22; --link:#58a6ff;
  }
}
*{box-sizing:border-box;}
html{ -webkit-text-size-adjust:100%; }
body{
  margin:0; padding:32px 20px 96px;
  background:var(--bg); color:var(--fg);
  font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Hiragino Sans GB","Microsoft YaHei",Roboto,Helvetica,Arial,sans-serif,"Apple Color Emoji","Segoe UI Emoji";
  line-height:1.7; font-size:16px; word-wrap:break-word;
}
.fns-doc{ max-width:var(--maxw); margin:0 auto; }
.fns-doc h1,.fns-doc h2,.fns-doc h3,.fns-doc h4{ line-height:1.3; margin:1.6em 0 0.6em; }
.fns-doc h1{ font-size:1.9em; border-bottom:1px solid var(--border); padding-bottom:.3em; }
.fns-doc h2{ font-size:1.5em; border-bottom:1px solid var(--border); padding-bottom:.3em; }
.fns-doc img{ max-width:100%; height:auto; }
.fns-doc video,.fns-doc audio{ max-width:100%; }
.fns-doc a{ color:var(--link); }
.fns-doc pre{ background:var(--code-bg); padding:14px 16px; border-radius:8px; overflow:auto; }
.fns-doc code{ background:var(--code-bg); padding:.15em .4em; border-radius:5px; font-size:.9em; }
.fns-doc pre code{ background:none; padding:0; }
.fns-doc blockquote{ margin:1em 0; padding:.2em 1em; color:var(--muted); border-left:.3em solid var(--border); }
.fns-doc table{ border-collapse:collapse; display:block; overflow:auto; max-width:100%; }
.fns-doc th,.fns-doc td{ border:1px solid var(--border); padding:6px 13px; }
.fns-doc hr{ border:0; border-top:1px solid var(--border); margin:1.6em 0; }
.fns-placeholder{
  display:inline-block; margin:.4em 0; padding:.3em .7em; border-radius:6px;
  background:var(--code-bg); color:var(--muted); font-size:.9em;
  border:1px dashed var(--border);
}
.fns-footer{ max-width:var(--maxw); margin:40px auto 0; padding-top:16px; border-top:1px solid var(--border); color:var(--muted); font-size:.8em; }
`

// shareDocTmpl wraps the pre-sanitized HTML body in a standalone document.
// {{.Body}} is injected as trusted HTML (template.HTML) because it has already
// passed through bluemonday; html/template therefore renders it verbatim.
//
// shareDocTmpl 把已净化的 HTML 正文包裹为独立文档。{{.Body}} 以可信 HTML
// （template.HTML）注入，因为它已通过 bluemonday 净化；html/template 据此原样渲染。
const shareDocTmpl = `<!DOCTYPE html>
<html translate="no">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta name="google" content="notranslate">
<meta name="robots" content="noindex, nofollow">
<title>{{.Title}}</title>
<style>` + shareBaseCSS + `</style>
</head>
<body>
<div class="fns-doc">
{{.Body}}
</div>
{{if .ShowFooter}}<div class="fns-footer">Shared via Fast Note Sync</div>{{end}}
</body>
</html>`

// sharePasswordTmpl is the password-entry form for protected html shares.
// It POSTs back to the same URL; the handler re-renders the document on success
// or this form (with an error note) on failure.
//
// sharePasswordTmpl 是受保护 html 分享的密码输入表单。POST 回同一 URL；
// 成功时处理器渲染文档，失败时重新渲染此表单（带错误提示）。
const sharePasswordTmpl = `<!DOCTYPE html>
<html translate="no">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta name="google" content="notranslate">
<meta name="robots" content="noindex, nofollow">
<title>Shared document</title>
<style>` + shareBaseCSS + `
.fns-pwd-card{ max-width:360px; margin:12vh auto 0; }
.fns-pwd-card h1{ border:0; font-size:1.3em; }
.fns-input{ width:100%; padding:10px 12px; border-radius:8px; border:1px solid var(--border); background:var(--bg); color:var(--fg); font-size:15px; }
.fns-btn{ margin-top:14px; width:100%; padding:10px 12px; border:0; border-radius:8px; background:var(--link); color:#fff; font-size:15px; cursor:pointer; }
.fns-err{ color:#d1242f; font-size:.85em; margin-top:8px; min-height:1em; }
@media (prefers-color-scheme: dark){ .fns-err{ color:#ff7b72; } }
</style>
</head>
<body>
<form class="fns-pwd-card" method="POST" autocomplete="off">
<h1>🔒 Shared document</h1>
<p style="color:var(--muted);font-size:.9em;margin-top:.2em">This share is password-protected.</p>
<input class="fns-input" type="password" name="password" placeholder="Password" autofocus>
<div class="fns-err">{{if .Error}}Incorrect password.{{end}}</div>
<button class="fns-btn" type="submit">View</button>
</form>
</body>
</html>`

// shareErrorTmpl is the generic error page shown when a share is invalid,
// revoked, or expired. It deliberately reveals no internal details.
//
// shareErrorTmpl 是当分享无效、已撤销或已过期时显示的通用错误页，刻意不透露
// 任何内部细节。
const shareErrorTmpl = `<!DOCTYPE html>
<html translate="no">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta name="robots" content="noindex, nofollow">
<title>Share unavailable</title>
<style>` + shareBaseCSS + `
.fns-err-card{ max-width:420px; margin:18vh auto 0; text-align:center; }
.fns-err-card h1{ border:0; font-size:1.4em; }
</style>
</head>
<body>
<div class="fns-err-card">
<h1>🔗 Share unavailable</h1>
<p style="color:var(--muted)">This share does not exist, has been revoked, or has expired.</p>
</div>
</body>
</html>`

var (
	shareDocTpl      = template.Must(template.New("shareDoc").Parse(shareDocTmpl))
	sharePasswordTpl = template.Must(template.New("sharePwd").Parse(sharePasswordTmpl))
	shareErrorTpl    = template.Must(template.New("shareErr").Parse(shareErrorTmpl))
)

type shareDocData struct {
	Title      string
	Body       template.HTML
	ShowFooter bool
}

type sharePwdData struct {
	Error bool
}

// applyShareSecurityHeaders sets the CSP and related hardening headers on a
// server-rendered share response.
// applyShareSecurityHeaders 在服务端渲染的分享响应上设置 CSP 等加固响应头。
func applyShareSecurityHeaders(c *gin.Context) {
	c.Header("Content-Security-Policy", shareCSP)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Cache-Control", "no-store")
}

// renderShareErrorPage writes the generic share error page.
// renderShareErrorPage 输出通用分享错误页。
func renderShareErrorPage(c *gin.Context) {
	applyShareSecurityHeaders(c)
	c.Status(http.StatusNotFound)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = shareErrorTpl.Execute(c.Writer, nil)
}

// renderSharePasswordPage writes the password form, optionally flagging a
// previous failed attempt.
// renderSharePasswordPage 输出密码表单，可选地标记上次校验失败。
func renderSharePasswordPage(c *gin.Context, verifyError bool) {
	applyShareSecurityHeaders(c)
	c.Status(http.StatusOK)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = sharePasswordTpl.Execute(c.Writer, sharePwdData{Error: verifyError})
}

// renderShareHtmlDocument writes the final rendered, sanitized document.
// renderShareHtmlDocument 输出最终渲染、已净化的文档。
func renderShareHtmlDocument(c *gin.Context, result *dto.HtmlRenderResult) {
	applyShareSecurityHeaders(c)
	c.Status(http.StatusOK)
	c.Header("Content-Type", "text/html; charset=utf-8")
	title := strings.TrimSpace(result.Title)
	if title == "" {
		title = "Shared document"
	}
	_ = shareDocTpl.Execute(c.Writer, shareDocData{
		Title:      title,
		Body:       template.HTML(result.HtmlBody),
		ShowFooter: true,
	})
}

// serveShareHtmlMode handles an html-mode share page request: it reads the
// password (POST form or GET query), calls RenderSharedHtml, and dispatches to
// the password form / document / error page accordingly.
//
// serveShareHtmlMode 处理 html 模式分享页请求：读取密码（POST 表单或 GET 查询），
// 调用 RenderSharedHtml，并据此分发到密码表单 / 文档 / 错误页。
func serveShareHtmlMode(c *gin.Context, appContainer *app.App, token string) {
	// Read password from POST form first, then GET query.
	// 优先从 POST 表单读取密码，其次 GET 查询。
	password := c.PostForm("password")
	if password == "" {
		password = c.Query("password")
	}

	result, err := appContainer.ShareService.RenderSharedHtml(c.Request.Context(), token, password)
	if err != nil {
		// Unexpected internal error: log (no detail leakage to client).
		// 非预期内部错误：记录日志（不向客户端泄露细节）。
		if lg := appContainer.Logger(); lg != nil {
			lg.Warn("share html render failed: " + err.Error())
		}
		renderShareErrorPage(c)
		return
	}
	if result == nil || result.NotFound {
		renderShareErrorPage(c)
		return
	}
	if result.NeedPassword {
		renderSharePasswordPage(c, result.VerifyError)
		return
	}
	renderShareHtmlDocument(c, result)
}
