// Package service implements the business logic layer
// Package service 实现业务逻辑层
package service

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/crypto/bcrypt"
	"go.uber.org/zap"

	"github.com/haierkeys/fast-note-sync-service/internal/domain"
	"github.com/haierkeys/fast-note-sync-service/internal/dto"
)

// maxHtmlRenderBytes bounds the size of an HTML document the server will read
// and render for a share. Larger payloads are refused to protect the renderer
// and the sanitization stage from oversized inputs.
//
// maxHtmlRenderBytes 限制服务端为分享读取并渲染的 HTML 文档大小。超出则拒绝，
// 以保护渲染与净化阶段免受超大输入影响。
const maxHtmlRenderBytes = 5 * 1024 * 1024 // 5 MB

// shareMarkdown is the goldmark instance used to convert a shared note's
// markdown body into HTML for the server-rendered share page. GFM extensions
// (tables, strikethrough, autolinks) plus task lists are enabled to match the
// Obsidian-flavored authoring experience. The HTML renderer runs in unsafe
// mode so that the share-pipeline-inserted raw HTML (e.g. <img>/<video> for
// resolved attachments, placeholder <div>s) passes through verbatim; safety is
// then enforced downstream by bluemonday sanitization.
//
// shareMarkdown 是用于把分享笔记 markdown 正文转换为 HTML 的 goldmark 实例。
// 启用 GFM 扩展（表格、删除线、自动链接）与任务列表，以贴合 Obsidian 风格的
// 写作体验。HTML 渲染器以 unsafe 模式运行，使分享流程插入的原始 HTML
// （如已解析附件的 <img>/<video>、占位 <div>）原样通过；安全性由下游的
// bluemonday 净化保障。
var shareMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.Linkify, extension.TaskList),
	goldmark.WithRendererOptions(html.WithUnsafe()),
)

// shareHTMLPolicy is the bluemonday policy applied to every server-rendered
// share HTML document before it is placed in the sandboxed iframe. It starts
// from UGCPolicy (rich but script-stripping) and relaxes a few attributes
// needed for authored HTML pages (inline styles, class/id) while keeping all
// script execution vectors removed.
//
// shareHTMLPolicy 是对每个服务端渲染的分享 HTML 文档（放入沙箱 iframe 前）
// 应用的 bluemonday 策略。以 UGCPolicy（丰富但剥离脚本）为基础，放开作者
// HTML 页面所需的若干属性（内联样式、class/id），同时持续移除所有脚本执行途径。
var shareHTMLPolicy = buildShareHTMLPolicy()

func buildShareHTMLPolicy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()

	// Media elements commonly authored in .html files or inserted by the
	// share rewrite pipeline.
	// 媒体元素：.html 文件常见或由分享改写流程插入。
	p.AllowElements("video", "audio", "source")
	p.AllowAttrs("src", "controls", "width", "height", "poster", "alt", "title", "preload", "loop", "muted", "autoplay").
		OnElements("img", "video", "audio", "source")

	// Allow class/id/style globally so authored HTML keeps its layout and
	// theming. bluemonday sanitizes CSS values (e.g. strips expression()/url()
	// vectors) and drops on* handlers / javascript: URLs regardless.
	// 全局允许 class/id/style，使作者 HTML 保留布局与主题。bluemonday 会净化
	// CSS 取值（如剥离 expression()/url() 向量），并始终丢弃 on* 处理器与
	// javascript: URL。
	p.AllowAttrs("class", "id", "style").Globally()
	p.AllowAttrs("title").Globally()

	// Allow data: and blob: URLs (e.g. inlined images) on media elements.
	// 在媒体元素上允许 data: 与 blob: URL（如内联图片）。
	p.AllowURLSchemes("data", "blob")
	p.AllowDataURIImages()

	return p
}

// markdownToHTML converts a markdown string to HTML using the shared goldmark
// instance. On conversion error it falls back to the raw input so the page
// still renders (sanitization still applies).
//
// markdownToHTML 用共享 goldmark 实例把 markdown 转为 HTML。转换出错时回退为
// 原始输入，使页面仍可渲染（净化仍会执行）。
func markdownToHTML(md string) string {
	var buf bytes.Buffer
	if err := shareMarkdown.Convert([]byte(md), &buf); err != nil {
		return md
	}
	return buf.String()
}

// sanitizeShareHTML applies the bluemonday policy, returning sanitized HTML
// safe to embed in the share page.
// sanitizeShareHTML 应用 bluemonday 策略，返回可安全嵌入分享页的已净化 HTML。
func sanitizeShareHTML(in string) string {
	return shareHTMLPolicy.Sanitize(in)
}

// placeholderUnresolvedEmbeds replaces any remaining Obsidian ![[...]] embeds
// (those whose target did not resolve to a synced file) with a placeholder
// marker. Resolved embeds have already been converted to <img>/<video>/... by
// rewriteObsidianEmbeds, so only unresolved ones remain.
//
// placeholderUnresolvedEmbeds 把剩余的 Obsidian ![[...]] 嵌入（目标未同步、
// 无法解析的）替换为占位标记。能解析的嵌入已被 rewriteObsidianEmbeds 转为
// <img>/<video>/...，故此处仅剩未解析的。
func placeholderUnresolvedEmbeds(content string) string {
	return attachmentRegex.ReplaceAllStringFunc(content, func(match string) string {
		sub := attachmentRegex.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		ref := extractObsidianEmbedPath(sub[1])
		if ref == "" || !isLocalSharePath(ref) {
			return match
		}
		return `<div class="fns-placeholder">📎 ` + missingAttachmentLabel + `</div>`
	})
}

// missingAttachmentLabel is the neutral placeholder text shown for an
// attachment reference that could not be resolved to a synced file.
// missingAttachmentLabel 是当附件引用无法解析到已同步文件时显示的中性占位文案。
const missingAttachmentLabel = "附件未同步"

// placeholderUnresolvedMedia replaces <img>/<video>/<audio>/<source> tags whose
// src still points at a local (unresolved) path with a placeholder. Tags whose
// src was already rewritten to an authorized /api/share/file URL, or which
// reference an external URL / data: URI, are left untouched.
//
// placeholderUnresolvedMedia 把 src 仍指向本地（未解析）路径的
// <img>/<video>/<audio>/<source> 标签替换为占位。src 已被改写为已授权的
// /api/share/file URL，或引用外部 URL / data: URI 的标签保持不变。
func placeholderUnresolvedMedia(content string) string {
	res := replaceUnresolvedMediaRegex(content, htmlImageRegex)
	for _, re := range htmlMediaRegexes {
		res = replaceUnresolvedMediaRegex(res, re)
	}
	return res
}

func replaceUnresolvedMediaRegex(content string, re *regexp.Regexp) string {
	return re.ReplaceAllStringFunc(content, func(match string) string {
		sub := re.FindStringSubmatch(match)
		if len(sub) < 4 {
			return match
		}
		src := strings.TrimSpace(sub[3])
		if src == "" || !isLocalSharePath(src) {
			return match
		}
		return `<div class="fns-placeholder">📎 ` + missingAttachmentLabel + `</div>`
	})
}

// deriveTitle returns a human-friendly title for a shared resource: the first
// H1 heading in a note, otherwise the file name without extension.
// deriveTitle 返回分享资源的人类可读标题：笔记的第一个一级标题，否则取去扩展名的文件名。
func deriveTitle(firstHeading, fallbackPath string) string {
	if t := strings.TrimSpace(firstHeading); t != "" {
		return t
	}
	base := filepath.Base(fallbackPath)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// firstMarkdownHeading scans markdown content for the first "# " heading text.
// firstMarkdownHeading 在 markdown 内容中查找首个 "# " 标题文本。
func firstMarkdownHeading(content string) string {
	for _, line := range strings.Split(content, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(t, "# "))
		}
	}
	return ""
}

// GetShareRenderMode returns the render mode of a valid, accessible share
// without loading resource content. See the ShareService interface comment.
// GetShareRenderMode 返回有效且可访问分享的渲染模式，不加载资源内容。详见接口注释。
func (s *shareService) GetShareRenderMode(ctx context.Context, shareToken string) (string, bool) {
	entity, err := s.tokenManager.ShareParse(shareToken)
	if err != nil {
		return "", false
	}
	share, err := s.repo.GetByID(ctx, entity.UID, entity.SID)
	if err != nil || share == nil {
		return "", false
	}
	if share.Status != domain.UserShareStatusActive {
		return "", false
	}
	if !share.ExpiresAt.IsZero() && time.Now().After(share.ExpiresAt) {
		return "", false
	}
	if share.RenderMode == "" {
		return "md", true
	}
	return share.RenderMode, true
}

// RenderSharedHtml server-renders a share whose render_mode is "html".
// See the ShareService interface comment for the full contract.
// RenderSharedHtml 服务端渲染 render_mode 为 "html" 的分享。完整契约见接口注释。
func (s *shareService) RenderSharedHtml(ctx context.Context, shareToken string, password string) (*dto.HtmlRenderResult, error) {
	res := &dto.HtmlRenderResult{}

	// 1. Parse the (stateless) share token → SID / UID / token expiry.
	// 1. 解析（无状态）分享 token → SID / UID / token 过期时间。
	entity, err := s.tokenManager.ShareParse(shareToken)
	if err != nil {
		res.NotFound = true
		return res, nil
	}

	// 2. Load the share record from the owner's database.
	// 2. 从资源所有者库加载分享记录。
	share, err := s.repo.GetByID(ctx, entity.UID, entity.SID)
	if err != nil || share == nil {
		res.NotFound = true
		return res, nil
	}

	// 3. Status + share-level expiry.
	// 3. 状态 + 分享级别过期。
	if share.Status != domain.UserShareStatusActive {
		res.NotFound = true
		return res, nil
	}
	if !share.ExpiresAt.IsZero() && time.Now().After(share.ExpiresAt) {
		res.NotFound = true
		return res, nil
	}
	res.ExpiresAt = share.ExpiresAt

	// Only html-mode shares are rendered here; anything else is treated as
	// not found for this route (the caller branches on render_mode upstream).
	// 仅渲染 html 模式分享；其余视为本路由未找到（调用方在上游按 render_mode 分支）。
	if share.RenderMode != "html" {
		res.NotFound = true
		return res, nil
	}

	// 4. Password gate. The form is rendered by the route handler when
	// NeedPassword is set; a wrong password sets VerifyError so the form can
	// show an inline error.
	// 4. 密码校验。NeedPassword 时由路由处理器渲染表单；密码错误置 VerifyError，
	// 供表单内联回显错误。
	if share.Password != "" {
		if password == "" {
			res.NeedPassword = true
			return res, nil
		}
		// anti-bruteforce delay, mirrors VerifyShare
		// 防暴破延迟，与 VerifyShare 一致
		time.Sleep(100 * time.Millisecond)
		if err := bcrypt.CompareHashAndPassword([]byte(share.Password), []byte(password)); err != nil {
			res.NeedPassword = true
			res.VerifyError = true
			return res, nil
		}
	}

	// Count the view (aggregated, flushed periodically).
	// 记录访问（聚合，周期性落库）。
	s.RecordView(share.UID, share.ID)

	// 5. Resolve content + render to an HTML body.
	// 5. 解析内容并渲染为 HTML 正文。
	var body string
	switch share.ResType {
	case "note":
		body, res.Title = s.renderSharedNoteHtml(ctx, share, shareToken, password)
	case "file":
		body, res.Title = s.renderSharedFileHtml(ctx, share, shareToken, password)
	default:
		res.NotFound = true
		return res, nil
	}

	if body == "" {
		res.NotFound = true
		return res, nil
	}

	// 6. Replace any unresolved local media/embed references with placeholders
	//    (decision: ignore unsynced attachments and show a placeholder), then
	//    sanitize with bluemonday.
	// 6. 把未解析的本地媒体/嵌入引用替换为占位（决策：未同步附件忽略并占位），
	//    再用 bluemonday 净化。
	body = placeholderUnresolvedMedia(body)
	body = sanitizeShareHTML(body)

	res.HtmlBody = body
	return res, nil
}

// renderSharedNoteHtml converts a shared note's markdown to HTML for the
// server-rendered page, rewriting resolved attachment references to authorized
// /api/share/file URLs and authorizing newly-resolved files on the share record.
// Returns (htmlBody, title). An empty body signals the note could not be loaded.
//
// renderSharedNoteHtml 把分享笔记的 markdown 转为 HTML（服务端渲染），把已解析
// 的附件引用改写为已授权的 /api/share/file URL，并将新解析到的文件授权到分享
// 记录。返回 (htmlBody, title)；空 body 表示笔记无法加载。
func (s *shareService) renderSharedNoteHtml(ctx context.Context, share *domain.UserShare, shareToken, password string) (string, string) {
	note, err := s.noteRepo.GetByID(ctx, share.ResID, share.UID)
	if err != nil || note == nil || note.Action == domain.NoteActionDelete {
		return "", ""
	}

	// Resolve attachment references from the original markdown content.
	// 从原始 markdown 内容解析附件引用。
	fileRefs, _ := s.resolveSharedNoteFiles(ctx, share.UID, note.VaultID, note.Path, note.Content)

	// Authorize newly-resolved file references on the share record so the
	// share API will serve them (mirrors GetSharedNote).
	// 将新解析到的文件引用授权到分享记录，使分享 API 能下发它们（与
	// GetSharedNote 一致）。
	if len(fileRefs) > 0 {
		if updated, changed := mergeShareFileResources(share.Resources, fileRefs); changed {
			if err := s.repo.UpdateResources(ctx, share.UID, share.ID, updated); err == nil {
				share.Resources = updated
			} else {
				s.logger.Warn("renderSharedNoteHtml UpdateResources failed", zap.Error(err))
			}
		}
	}

	// Run the same rewrite pipeline as GetSharedNote (resolved refs → API URLs),
	// drop unresolved ![[...]] embeds to placeholders, then markdown→HTML.
	// 运行与 GetSharedNote 相同的改写流程（已解析引用 → API URL），把未解析的
	// ![[...]] 嵌入转为占位，再 markdown→HTML。
	rewritten := rewriteObsidianEmbeds(note.Content, fileRefs, shareToken, password)
	rewritten = rewriteMarkdownImageLinks(rewritten, fileRefs, shareToken, password)
	rewritten = rewriteHTMLImageSources(rewritten, fileRefs, shareToken, password)
	rewritten = rewriteHTMLMediaSources(rewritten, htmlVideoRegex, "video", fileRefs, shareToken, password)
	rewritten = rewriteHTMLMediaSources(rewritten, htmlAudioRegex, "audio", fileRefs, shareToken, password)
	rewritten = rewriteHTMLMediaSources(rewritten, htmlSourceRegex, "source", fileRefs, shareToken, password)
	rewritten = placeholderUnresolvedEmbeds(rewritten)

	htmlBody := markdownToHTML(rewritten)
	title := deriveTitle(firstMarkdownHeading(note.Content), note.Path)
	return htmlBody, title
}

// renderSharedFileHtml reads a shared .html file from disk and rewrites its
// local media references to authorized /api/share/file URLs. Returns
// (htmlBody, title). An empty body signals the file could not be loaded.
//
// renderSharedFileHtml 从磁盘读取分享的 .html 文件，并把其本地媒体引用改写为
// 已授权的 /api/share/file URL。返回 (htmlBody, title)；空 body 表示文件无法加载。
func (s *shareService) renderSharedFileHtml(ctx context.Context, share *domain.UserShare, shareToken, password string) (string, string) {
	file, err := s.fileRepo.GetByID(ctx, share.ResID, share.UID)
	if err != nil || file == nil || file.Action == domain.FileActionDelete {
		return "", ""
	}

	raw, err := os.ReadFile(file.SavePath)
	if err != nil {
		return "", ""
	}
	if len(raw) > maxHtmlRenderBytes {
		// Oversized payload: refuse to render.
		// 超大内容：拒绝渲染。
		return "", ""
	}
	content := string(raw)

	// Resolve local media references inside the HTML and authorize them.
	// 解析 HTML 内的本地媒体引用并授权。
	fileRefs, _ := s.resolveSharedNoteFiles(ctx, share.UID, file.VaultID, file.Path, content)
	if len(fileRefs) > 0 {
		if updated, changed := mergeShareFileResources(share.Resources, fileRefs); changed {
			if err := s.repo.UpdateResources(ctx, share.UID, share.ID, updated); err == nil {
				share.Resources = updated
			} else {
				s.logger.Warn("renderSharedFileHtml UpdateResources failed", zap.Error(err))
			}
		}
	}

	// Rewrite resolved local src references to authorized share API URLs.
	// 把已解析的本地 src 引用改写为已授权的分享 API URL。
	content = rewriteHTMLImageSources(content, fileRefs, shareToken, password)
	content = rewriteHTMLMediaSources(content, htmlVideoRegex, "video", fileRefs, shareToken, password)
	content = rewriteHTMLMediaSources(content, htmlAudioRegex, "audio", fileRefs, shareToken, password)
	content = rewriteHTMLMediaSources(content, htmlSourceRegex, "source", fileRefs, shareToken, password)

	title := deriveTitle("", file.Path)
	return content, title
}
