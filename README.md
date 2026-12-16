# download_center (`gsmhai.bbroot.com`)

面向 **ARM64 Ubuntu 26.04** 设计的超轻量软件下载服务器（**纯 Go 标准库零外部依赖** + 内嵌前端 + **Caddy 2 自动 HTTPS**）。

## 功能特点

- **极简对外下载页**：保留搜索框与分类筛选，无下载量、无节点状态；支持直接下载、固定最新版链接（`/dl/latest/sap-tool`）、SHA-256 校验与多行更新说明。
- **独立管理员登录 + 受保护后台**：
  - 点击右上角「登录」进入独立登录页（PBKDF2-HMAC-SHA256 密码哈希 + `HttpOnly` 会话 Cookie + 防暴力破解限流）。
  - **软件管理**：编辑简介/分类、切换最新版、删除历史版本（自动清理磁盘文件）。
  - **手动上传**：拖拽上传、实时进度条、大文件流式落盘 + 自动计算 SHA-256。
  - **流量与 IP 统计（仅后台可见）**：按实际发送字节统计今日/7 日流量、独立 IP 数、7 日趋势图、IP 下载明细搜索与 UTF-8 CSV 导出。
  - **GitHub Actions 联动**：支持 Bearer Token 鉴权推送（`POST /api/ci/upload`），完整支持**多行 `notes` 换行**。
- **HTTP Range 断点续传**：原生支持 `206 Partial Content`、`If-Range`、`ETag`，完美兼容浏览器续传、IDM、aria2、`curl -C -`。
- **超低资源占用**：Go + Caddy 合计常驻内存约 40–60 MB，零运行时依赖，在 Ubuntu 26.04 ARM64 上 2 秒原生编译完成。

---

## 一、从本地推送到 GitHub，再在 ARM64 服务器编译部署

### 1. 在本地推送本目录到您的 GitHub 仓库（私有/公开均可）

```powershell
cd C:\Users\admin\Desktop\Tool\OCloud\download_center
git init
git add .
git commit -m "init download_center"
git branch -M main
git remote add origin https://github.com/<你的用户名>/<你的仓库名>.git
git push -u origin main
```

### 2. 登录 Ubuntu 26.04 ARM64 服务器拉取并一键部署

先确认域名 `gsmhai.bbroot.com` 的 **A 记录**已指向服务器公网 IP，且云服务商安全组已放行 **TCP 80、443** 端口。

在 SSH 中执行：

```bash
git clone https://github.com/<你的用户名>/<你的仓库名>.git ~/download_center
cd ~/download_center

# 可选：自定义初始管理员密码（不传则自动生成强密码并在日志打印）
sudo DC_DOMAIN=gsmhai.bbroot.com DC_ADMIN_PASS="你的初始强密码" bash deploy/install.sh
```

如果未指定 `DC_ADMIN_PASS`，查看自动生成的初始密码：

```bash
sudo journalctl -u download-center -n 30 --no-pager
```

部署完成后直接访问：**`https://gsmhai.bbroot.com`**，点击右上角「登录」进入后台。

### 3. 后续更新代码

```bash
cd ~/download_center
git pull
sudo bash deploy/update.sh
```

---

## 二、配置 GitHub Actions 自动推送 `sap-tool`

1. 登录 `https://gsmhai.bbroot.com` 后台 → 切到 **「GitHub 联动」** → 复制 **Deploy API Token**。
2. 打开您的 `sap-tool` GitHub 仓库 → `Settings` → `Secrets and variables` → `Actions` → `New repository secret`：
   - Name: `GSMHAI_DEPLOY_TOKEN`
   - Value: 粘贴刚刚复制的 Token
3. 将本项目中的 [publish-sap-tool.yml.example](.github/workflows/publish-sap-tool.yml.example) 复制到 `sap-tool` 仓库的 `.github/workflows/publish-sap-tool.yml`，按需修改打包命令。
4. 之后每次在 GitHub 发布 Release（支持多行更新说明）或推送 `v*` Tag，软件包会自动推送到 `https://gsmhai.bbroot.com` 上线！

---

## 三、常用运维命令

```bash
# 查看服务状态与实时日志
sudo systemctl status download-center
sudo journalctl -u download-center -f

# 查看 Caddy HTTPS 证书与代理状态
sudo systemctl status caddy
sudo journalctl -u caddy -n 50 --no-pager

# 数据备份（打包整个数据与文件目录即可）
sudo tar -czf download_center_backup_$(date +%F).tar.gz /var/lib/download_center /etc/download_center.env
```

### 未来一机多用（加装其他工具）
Caddy 已自动启用 `/etc/caddy/conf.d/*.caddy`。以后在这台 6 GB 服务器上部署其他服务（如 Uptime Kuma、Memos、n8n），只需在 `/etc/caddy/conf.d/` 新建一个 `.caddy` 文件并执行 `sudo systemctl reload caddy` 即可自动获得独立 HTTPS 子域名。
