<div align="center">

![Taffy New API](/web/public/logo.png)

# Taffy New API

**基于 [QuantumNous/new-api](https://github.com/QuantumNous/new-api) 深度二次开发的一站式 AI 网关与多模态创作平台**

<p align="center">
  <strong>简体中文</strong> |
  <a href="./README.en.md">English</a>
</p>

<p align="center">
  <a href="https://api.taffcloud.xyz" target="_blank">
    <img src="https://img.shields.io/badge/Live_Demo-api.taffcloud.xyz-blue?style=flat-square" alt="Live Demo">
  </a>
  <a href="./LICENSE">
    <img src="https://img.shields.io/badge/License-AGPL--3.0-brightgreen?style=flat-square" alt="AGPL-3.0 License">
  </a>
  <a href="https://github.com/QuantumNous/new-api" target="_blank">
    <img src="https://img.shields.io/badge/Upstream-New_API_v1.0.0--rc.53-orange?style=flat-square" alt="Upstream Base">
  </a>
</p>

> 🌐 **在线体验 / 演示站点**：[https://api.taffcloud.xyz](https://api.taffcloud.xyz)

</div>

---

## ✨ 核心二开功能亮点

Taffy New API 在保留 [QuantumNous/new-api](https://github.com/QuantumNous/new-api) 完整多模型路由、计费与权限体系的基础上，针对 **多模态创作体验** 与 **中转站精细化运营** 做了大量深度二次开发：

### 🎨 1. 内置无限画布（`/canvas`）
基于 [basketikun/infinite-canvas](https://github.com/basketikun/infinite-canvas) 深度整合进控制台，无需额外独立部署：
- **本地参考素材落盘与 MIME 容错上传**：支持 `CANVAS_ASSET_STORAGE=local` 本地持久化，自动兼容浏览器拖拽、文件选择与剪贴板粘贴产生的多种 MP4/MOV/图片 MIME 声明，根治上传 415 报错。
- **全能参考与灵活视频参数**：统一全能参考工作流，支持 1–45s 时长与分辨率灵活调节，并兼容 OpenAI-video 标准视频接口协议。

### 🎬 2. 内置视频创作台（`/create`）
基于 [wide-trace/open-higgsfield](https://github.com/wide-trace/open-higgsfield)（OpenHiggsfield）整合：
- **统一提示词创作栏**：支持多模型视频与图像生成、参考素材挂载与参数预设。
- **作品画廊与在线预览下载**：支持生成历史自动持久化、任务状态轮询、视频在线预览与一键下载。

### ✨ 3. 模型广场与 API 密钥「分组 / 模型置顶」
- **后台可视化配置**：
  - 管理员可在「系统设置 → 分组设置」手动勾选置顶分组并调整排序；
  - 管理员可在「模型管理」列表中一键置顶主推模型（支持调整 `#1` / `#2` 等先后顺序）。
- **前台流光金框高亮**：
  - **API 密钥分组选择器**：被置顶的分组自动排在最前，并带有流光金框与 `✨ 推荐` 徽章；
  - **模型广场**：左侧置顶分组与主列表置顶模型均自动置顶并高亮展示，支持按权限自动过滤。

### 📊 4. 模型广场视频能力徽章与阶梯计费展示
- **视频能力参数一目了然**：自动展示每个视频模型的参考图上限、参考视频上限（或不支持提示）、参考音频上限、生成时长范围及提示词字符上限。
- **清晰的任务阶梯价**：支持按分辨率 / 有无参考视频 / 按次或按秒计费的分档价格明细展示，方便用户直观看清成本。

### 💰 5. 钱包充值记录、多套餐订阅与「活动兑换码按批次限领」
- **钱包充值记录与管理员备注**：用户端「钱包」新增充值记录列表，可查看在线充值、兑换码充值及管理员手动调整记录；管理员手动加额度时可填写**充值备注**，直接展示给客户。
- **多套餐并发订阅弹窗**：并发订阅弹窗完整展示全部已上架的天卡 / 周卡订阅套餐，不再只显示单一套餐。
- **兑换码按批次限领（防薅羊毛）**：生成活动兑换码时可开启「每人每批限领次数」（例如同批 10 张码每人限领 1 次），同一用户无法把整批活动码全部领空，且完全不影响后续新批次活动码的正常领取。

### 🛡️ 6. 安全加固与合规提示
- **全链路安全加固**：补齐 PAT 路由权限校验、钱包与充值接口频控、兑换码并发锁与事务原子性、视频参数解析防 ReDoS 等多项安全修复。
- **顶部区域使用提示横幅**：在控制台与公开页顶部提供醒目的区域使用提示横幅。

---

## 🚀 快速部署

使用 Docker Compose 即可快速启动，推荐通过环境变量开启本地画布素材存储：

```yaml
services:
  new-api:
    image: taffy/new-api:latest # 或自行使用仓库内 Dockerfile 构建
    container_name: new-api
    restart: always
    ports:
      - "3000:3000"
    volumes:
      - ./data:/data
    environment:
      - TZ=Asia/Shanghai
      - CANVAS_ASSET_STORAGE=local
      # 数据库与 Redis 配置请按需填写 SQL_DSN / REDIS_CONN_STRING / SESSION_SECRET
```

如需从源码自行构建镜像：

```bash
git clone https://github.com/Diana-Taffy/taffy-new-api.git
cd taffy-new-api
docker build -t taffy/new-api:latest .
```

> 更多基础环境变量、数据库及反向代理配置可参考上游官方文档：[docs.newapi.ai](https://docs.newapi.ai/zh/docs)。

---

## 🙏 开源致谢（上游与集成项目）

本项目站在以下优秀开源项目的肩膀上构建，特此向原作者与社区致谢：

| 项目 | 仓库地址 | 说明 |
|------|----------|------|
| **New API** | [QuantumNous/new-api](https://github.com/QuantumNous/new-api) | 核心 AI 网关框架（本仓库 Fork 自此项目，基于 [One API](https://github.com/songquanpeng/one-api)） |
| **Infinite Canvas** | [basketikun/infinite-canvas](https://github.com/basketikun/infinite-canvas) | 内置「无限画布」（`/canvas`）前端与创意工作流来源 |
| **OpenHiggsfield** | [wide-trace/open-higgsfield](https://github.com/wide-trace/open-higgsfield) | 内置「视频创作台」（`/create`）前端与创作工作流来源 |

---

## 📜 许可证与署名声明

本项目遵循上游 [GNU Affero 通用公共许可证 v3.0 (AGPLv3)](./LICENSE) 开源。

根据 AGPLv3 第 7 条及上游 [NOTICE](./NOTICE) 要求，保留以下声明：
- `Frontend design and development by New API contributors.`
- 原始项目地址：<https://github.com/QuantumNous/new-api>
- 第三方依赖许可详见 [THIRD-PARTY-LICENSES.md](./THIRD-PARTY-LICENSES.md)。
