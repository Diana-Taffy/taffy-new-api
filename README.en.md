<div align="center">

![Taffy New API](/web/public/logo.png)

# Taffy New API

**An enhanced all-in-one AI gateway and multimodal creation platform forked from [QuantumNous/new-api](https://github.com/QuantumNous/new-api)**

<p align="center">
  <a href="./README.md">简体中文</a> |
  <strong>English</strong>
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

> 🌐 **Live Demo / Hosted Service**: [https://api.taffcloud.xyz](https://api.taffcloud.xyz)

</div>

---

## ✨ Key Customizations

Built on top of [QuantumNous/new-api](https://github.com/QuantumNous/new-api), Taffy New API adds integrated multimodal creation tools and operational enhancements:

- **🎨 Embedded Infinite Canvas (`/canvas`)**: Integrated [basketikun/infinite-canvas](https://github.com/basketikun/infinite-canvas) with local asset persistence (`CANVAS_ASSET_STORAGE=local`), resilient MIME detection for drag-and-drop / clipboard uploads, universal reference mode, flexible 1–45s duration & resolution controls, and OpenAI-video standard compatibility.
- **🎬 Embedded Video Studio (`/create`)**: Integrated [wide-trace/open-higgsfield](https://github.com/wide-trace/open-higgsfield) (OpenHiggsfield) with a unified prompt bar, multi-model image/video generation, persistent history gallery, and online preview/download.
- **✨ Pinned Recommended Groups & Models**: Admin-configurable pinned groups (System Settings → Group Pricing) and one-click pinned models (Admin Models) with golden travelling-border highlight and `✨ Recommended` badges in both the API Key group selector and Model Plaza.
- **📊 Video Capability Badges & Task Tier Pricing**: Structured Model Plaza display for reference image/video/audio limits, generation duration, prompt length, and per-task / per-second resolution pricing tiers.
- **💰 Wallet Recharge Records, Multi-Plan Subscriptions & Batch-Limited Redemptions**: User-facing recharge history with admin top-up remarks, multi-plan concurrency subscription modal, and per-batch redemption code claim limits (preventing one user from claiming an entire promotional batch while allowing future batches).
- **🛡️ Security Hardening & Region Notice Banner**: Full PAT route coverage, rate limiting, transactional redemption concurrency locks, ReDoS-safe limit parsing, and a top region usage notice banner.

---

## 🚀 Quick Start

```bash
git clone https://github.com/Diana-Taffy/taffy-new-api.git
cd taffy-new-api
docker build -t taffy/new-api:latest .
```

Enable local reference asset storage by setting `CANVAS_ASSET_STORAGE=local` in your container environment. For full gateway configuration and database options, refer to the upstream [New API Documentation](https://docs.newapi.ai/en/docs).

---

## 🙏 Upstream Acknowledgements

| Project | Repository | Role |
|---------|------------|------|
| **New API** | [QuantumNous/new-api](https://github.com/QuantumNous/new-api) | Upstream AI gateway framework (forked from this repo; based on [One API](https://github.com/songquanpeng/one-api)) |
| **Infinite Canvas** | [basketikun/infinite-canvas](https://github.com/basketikun/infinite-canvas) | Embedded Infinite Canvas (`/canvas`) |
| **OpenHiggsfield** | [wide-trace/open-higgsfield](https://github.com/wide-trace/open-higgsfield) | Embedded Video Studio (`/create`) |

---

## 📜 License & Attribution

This project is licensed under the [GNU Affero General Public License v3.0 (AGPLv3)](./LICENSE).

In accordance with AGPLv3 Section 7 and [NOTICE](./NOTICE):
- `Frontend design and development by New API contributors.`
- Original project: <https://github.com/QuantumNous/new-api>
- See [THIRD-PARTY-LICENSES.md](./THIRD-PARTY-LICENSES.md) for third-party dependency licenses.
