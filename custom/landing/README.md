# Sub2API 独立精密光学流体首页（零域名耦合部署指南）

本目录提供与 Sub2API 原生代码**完全解耦**的自定义静态首页：

- **零修改原生代码**：无需改动 `backend/` 或 `frontend/`，后续合并上游更新零冲突。
- **零域名硬编码**：支持多个域名同时指向同一套 Sub2API，后续更换域名无需修改首页文件或后台配置。
- **自动同步后台配置与用户状态**（同域名反代部署时）：
  - `site_name`：自动替换导航栏品牌名、浏览器 `<title>`、对比表表头、页脚版权与路由核心节点（短 ASCII 名称）。
  - `site_subtitle`：采用方案 A，非空时替换 Hero 顶部胶囊标语，保留两行主标题；留空时展示默认双语文案。
  - `site_logo`：自动替换左上角 Logo（加载失败或未设置时回退内置 SVG Logo）。
  - `doc_url`：自动挂载至导航栏、底部与 CTA「接入文档」外链。
  - `api_base_url`：自动替换「一键接入」代码示例中的 Base URL（未设置时自动使用当前访问的 `window.location.origin`）。
  - `model_plaza_enabled` / `model_plaza_require_auth`：按主站规则自动显示或隐藏「模型广场」入口。
  - **本地偏好与登录态**：自动读取并双向同步主站的 `theme`（无本地配置时跟随系统深浅色）、`sub2api_locale` 语言以及登录态（未登录跳 `/login`，已登录用户跳 `/dashboard`，管理员跳 `/admin/dashboard`，所有跳转均通过 `target="_top"` 避免 iframe 套娃）。

---

## 为什么不要放进 Go 后端 `data/public/`？

Sub2API 后端全局中间件（`backend/internal/server/middleware/security_headers.go`）会对经由 Go 返回的非 API 响应统一附加 `X-Frame-Options: DENY` 和带随机 `nonce` 的 `Content-Security-Policy`，会拦截同源 iframe 嵌入与静态页脚本执行。

因此请通过**前置反代（Nginx / Caddy）直接托管 `/landing/` 路径**，不转发给 Go 后端。

---

## 零域名两步启用指南（推荐，多域名通用）

### 第一步：在反代中挂载 `/landing/` 静态目录

以下配置均使用 `SAMEORIGIN` 和 `frame-ancestors 'self'`，**不需要写死任何域名**，多个 `server_name` 或泛域名均可直接生效。

#### Nginx 示例

在指向 Sub2API 的 `server { ... }` 块中，于 `location /` 之前添加：

```nginx
location = /landing {
    return 301 /landing/;
}

location ^~ /landing/ {
    alias /path/to/sub2api/custom/landing/;
    index index.html;
    try_files $uri $uri/ =404;

    add_header X-Frame-Options "SAMEORIGIN" always;
    add_header Content-Security-Policy "frame-ancestors 'self';" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header Cache-Control "no-cache" always;
}
```

> 如果 Nginx 运行在 Docker 容器中，可将宿主机 `./custom/landing:/usr/share/nginx/landing:ro` 只读挂载进容器，并将上面的 `alias` 改为 `/usr/share/nginx/landing/`。

#### Caddy 示例

在 `Caddyfile` 对应站点块中，于 `reverse_proxy` 之前添加：

```caddy
redir /landing /landing/ 308

handle_path /landing/* {
    root * /path/to/sub2api/custom/landing
    header {
        X-Frame-Options "SAMEORIGIN"
        Content-Security-Policy "frame-ancestors 'self';"
        X-Content-Type-Options "nosniff"
        Cache-Control "no-cache"
    }
    file_server
}
```

### 第二步：在 Sub2API 管理后台配置 `home_content`

进入 **管理后台 → 系统设置 → 站点设置 → 首页内容（`home_content`）**，填入以下**不含域名**的一行 HTML：

```html
<iframe src="/landing/" style="display:block;width:100%;height:100vh;border:0;" allowfullscreen></iframe>
```

保存后刷新首页即可生效。

> 原理说明：Sub2API 后端 `DefaultCSPPolicy` 与 `SecurityHeaders` 原生包含 `frame-src 'self'`，因此任何绑定到该实例的域名通过相对路径 `/landing/` 嵌入首页均自动放行。

---

## 可选功能与调试

### 1. 临时呼出「光学流体调参」面板
生产环境默认隐藏右下角调参浮窗。如需在线调参或预览 `液态黑曜石` / `量子水银` / `极光棱镜` 三种材质，只需在浏览器地址栏追加 `?studio=1`：

- `https://你的域名/home?studio=1`
- 或 `https://你的域名/landing/?studio=1`

### 2. 自定义默认流体参数
可在 `custom/landing/index.html` 中直接调整 `LANDING_CONFIG` 默认值：

- `defaultMaterial`：`'obsidian'`（默认，液态黑曜石） / `'chrome'`（量子水银） / `'prism'`（极光棱镜）
- `defaultSpeed`：默认 `1.0`
- `defaultSheen`：默认 `1.0`
- `defaultContour`：默认 `0.80`
- `showOpticsLab`：默认 `false`

### 3. 如需部署在外部独立域名（跨源托管）
如果未来把 `index.html` 托管在 Cloudflare Pages 等外部静态服务上（非同域名反代）：

1. 在静态托管平台允许被你的 Sub2API 主站域名 iframe 嵌入（不要返回 `X-Frame-Options: DENY`）。
2. 在 Sub2API 后台 `home_content` 直接填外部完整 URL，例如：`https://landing.example.com/?app=https://api.example.com`（后端 `GetFrameSrcOrigins` 会自动放行该外部 origin 的 `frame-src`）。
3. 注意：跨源模式下受浏览器同源策略限制，无法直接读取主站的 `localStorage` 登录态与 `window.parent.__APP_CONFIG__`，按钮默认跳转至 `?app=` 指定的主站 `/login`。
