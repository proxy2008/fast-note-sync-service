package dto

import (
	"time"

	pkgapp "github.com/haierkeys/fast-note-sync-service/pkg/app"
)

// ShareCreateRequest Request parameters for creating a share
// 创建分享请求
type ShareCreateRequest struct {
	Vault    string `json:"vault" binding:"required" example:"defaultVault"` // Vault name // 保险库名称
	Path     string `json:"path" binding:"required" example:"ReadMe.md"`     // Resource path // 资源路径
	PathHash  string `json:"pathHash" binding:"required" example:"hash123"`   // Resource path Hash // 资源路径哈希
	Password  string `json:"password" example:"123456"`                       // Share password // 分享密码
	ExpireAt  int64  `json:"expireAt" example:"1700000000"`                   // Expiration timestamp (unix seconds); 0 or omitted means the share never expires // 过期时间戳（unix 秒）；0 或不传表示永久有效
	RenderMode string `json:"renderMode" example:"html"`                      // Render mode: md (markdown viewer, default) or html (server-rendered HTML). Forced to "html" for .html files. // 渲染模式：md（markdown 查看页，默认）或 html（服务端渲染 HTML）。.html 文件强制为 html。
}

// ShareQueryRequest Request parameters for querying a share
// 查询分享请求
type ShareQueryRequest struct {
	Vault    string `json:"vault" form:"vault" binding:"required" example:"defaultVault"`  // Vault name // 保险库名称
	Path     string `json:"path" form:"path" binding:"required" example:"ReadMe.md"`       // Resource path // 资源路径
	PathHash string `json:"pathHash" form:"pathHash" binding:"required" example:"hash123"` // Resource path Hash // 资源路径哈希
}

// ShareCancelRequest Request parameters for cancelling a share
// 取消分享请求
type ShareCancelRequest struct {
	Vault    string `json:"vault" binding:"required" example:"defaultVault"` // Vault name // 保险库名称
	ID       int64  `json:"id" example:"1"`                                  // Share ID (optional) // 分享 ID (可选)
	Path     string `json:"path" example:"ReadMe.md"`                        // Resource path (optional) // 资源路径 (可选)
	PathHash string `json:"pathHash" example:"hash123"`                      // Resource path Hash (optional) // 资源路径哈希 (可选)
}

// ShareResourceRequest Request parameters for retrieving a shared resource
// 分享资源获取请求
type ShareResourceRequest struct {
	ID       int64  `json:"id" form:"id" binding:"required" example:"1"` // Resource ID // 资源 ID
	Password string `json:"password" form:"password" example:"123456"`   // Share password // 分享密码
}

// SharePasswordUpdateRequest Request parameters for updating share password
// 更新分享密码请求
type SharePasswordUpdateRequest struct {
	Vault    string `json:"vault" binding:"required" example:"test"`          // Vault name // 保险库名称
	Path     string `json:"path" binding:"required" example:"未命名.md"`         // Resource path // 资源路径
	PathHash string `json:"pathHash" binding:"required" example:"-677306325"` // Resource path Hash // 资源路径哈希
	Password string `json:"password" example:"123456"`                        // New password // 新密码
	ExpireAt int64  `json:"expireAt" example:"1700000000"`                    // Expiration timestamp (unix seconds); 0 or omitted means the share never expires // 过期时间戳（unix 秒）；0 或不传表示永久有效
}

// ShareShortLinkCreateRequest Request parameters for creating a short link
// 创建短链请求
type ShareShortLinkCreateRequest struct {
	Vault    string `json:"vault" binding:"required" example:"work"`                            // Vault name // 库名
	Path     string `json:"path" binding:"required" example:"notes/todo.md"`                    // Path // 路径
	PathHash string `json:"pathHash" binding:"required" example:"..."`                          // Path hash // 路径哈希
	URL      string `json:"url" example:"https://example.com/share/129/CNmkmQlq0s-4elT3NuZG2w"` // Full share URL from client; if provided, used directly without regenerating token // 客户端传入的完整分享链接，非空时直接使用，不重新生成 token
	IsForce  bool   `json:"is_force" example:"false"`                                           // Whether to force regeneration // 是否强制重新生成
}

// ShareListRequest Request parameters for listing shares
// 分享列表请求
type ShareListRequest struct {
	pkgapp.PaginationRequest
	SortBy    string `json:"sort_by" form:"sort_by" example:"created_at"` // Sort field: created_at, updated_at, expires_at // 排序字段: created_at, updated_at, expires_at
	SortOrder string `json:"sort_order" form:"sort_order" example:"desc"` // Sort direction: asc or desc // 排序方向: asc 或 desc
}

// ---------------- DTO / Response ----------------

// ShareCreateResponse Response for creating a share
// 创建分享响应
type ShareCreateResponse struct {
	ID         int64     `json:"id"`         // ID of the note or file table (primary resource ID) // 笔记或文件表 ID（主资源 ID）
	Type       string    `json:"type"`       // Resource type: note or file // 资源类型：笔记（note）或文件（file）
	Token      string    `json:"token"`      // Share Token // 分享 Token
	IsPassword bool      `json:"isPassword"` // Whether password is set // 是否设置了密码
	RenderMode string    `json:"renderMode"` // Render mode: md or html // 渲染模式：md 或 html
	ExpiresAt  time.Time `json:"expiresAt"`  // Expiration time // 过期时间
	ShortLink  string    `json:"shortLink"`  // Short link // 短链
	BaseUrl    string    `json:"baseUrl"`    // Base URL for sharing // 分享基础 URL
}

// ShareListItem Represents a share item in list
// ShareListItem 分享列表项
type ShareListItem struct {
	ID           int64               `json:"id"`           // Share ID // 分享记录 ID
	UID          int64               `json:"uid"`          // User ID // 用户 ID
	Title        string              `json:"title"`        // Resource title (note title or file name) // 资源标题（笔记标题或文件名）
	URL          string              `json:"url"`          // Share URL (path format: /id/token) // 分享 URL (路径格式: /id/token)
	Resources    map[string][]string `json:"res"`          // Authorized resources // 资源授权列表
	RenderMode   string              `json:"renderMode"`   // Render mode: md or html // 渲染模式：md 或 html
	NotePath     string              `json:"notePath"`     // Note path, for frontend share filter matching // 笔记路径，用于前端分享筛选匹配
	VaultName    string              `json:"vaultName"`    // Vault name where the note belongs // 笔记所属仓库名
	IsPassword   bool                `json:"isPassword"`   // Whether password is set // 是否设置了密码
	Status       int64               `json:"status"`       // Status: 1-Active, 2-Cancelled // 状态: 1-有效, 2-已撤销
	ViewCount    int64               `json:"viewCount"`    // View count // 访问次数
	LastViewedAt time.Time           `json:"lastViewedAt"` // Last viewed time // 最后访问时间
	ExpiresAt    time.Time           `json:"expiresAt"`    // Expiration time // 过期时间
	ShortLink    string              `json:"shortLink"`    // Short link // 短链
	CreatedAt    time.Time           `json:"createdAt"`    // Created at // 创建时间
	UpdatedAt    time.Time           `json:"updatedAt"`    // Updated at // 更新时间
	BaseUrl      string              `json:"baseUrl"`      // Base URL for sharing // 分享基础 URL
}

// ShareListResponse Response for listing shares
// 分享列表响应
type ShareListResponse struct {
	Items []*ShareListItem `json:"items"` // Share list // 分享列表
}

// HtmlRenderResult holds the server-rendered HTML share page data produced by
// ShareService.RenderSharedHtml. It is consumed by the /share/:id/:token route
// to branch between: an error page (NotFound), a password form (NeedPassword),
// or the rendered sanitized HTML (HtmlBody inside a sandboxed iframe).
//
// HtmlRenderResult 保存服务端渲染的 HTML 分享页数据，由
// ShareService.RenderSharedHtml 产出。/share/:id/:token 路由据此分支：
// 错误页（NotFound）、密码表单（NeedPassword）或渲染后的已净化 HTML
// （HtmlBody，置于沙箱 iframe 内）。
type HtmlRenderResult struct {
	Title        string    `json:"-"` // Page title (note title or file name) // 页面标题（笔记标题或文件名）
	HtmlBody     string    `json:"-"` // Sanitized HTML body for sandboxed iframe srcdoc // 已净化的 HTML 正文，用于沙箱 iframe srcdoc
	ExpiresAt    time.Time `json:"-"` // Share expiration time // 分享过期时间
	NeedPassword bool      `json:"-"` // Share is password-protected and password not provided/invalid // 需要密码（未提供或校验失败）
	VerifyError  bool      `json:"-"` // Password was provided but invalid (re-render form with error) // 密码已提供但校验失败（回显错误重新渲染表单）
	NotFound     bool      `json:"-"` // Share not found / revoked / expired / token invalid // 分享不存在/已撤销/已过期/token 非法
}

