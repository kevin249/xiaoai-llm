# xiaoai-llm

> **让小米音箱（LX04 / X08E / S12A）接入 Home Assistant：保留原生小爱 + 零抢答接管 DeepSeek / ChatGPT + 落雪跨房间免费点歌。**

![Platform](https://img.shields.io/badge/Device-LX04%20%7C%20X08E%20%7C%20S12A-blue)
![Android](https://img.shields.io/badge/Android-8.1%20%7C%209-green)
![Home Assistant](https://img.shields.io/badge/Home%20Assistant-Ready-41BDF5)
![License](https://img.shields.io/badge/License-Apache%202.0-lightgrey)

[🚀 快速部署](docs/deployment.md) · [📐 技术方案](docs/design.md) · [📦 下载 LX04 APK](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-LX04.apk) · [📦 下载 X08E APK](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-X08E.apk)

---

## ✨ 开口就能做什么？

| 场景 | 你只需这样说 | 实际发生的事 |
| --- | --- | --- |
| **日常控制** | 「小爱同学，设一个五分钟的计时器」 | **原生小爱**照常执行，闹钟、米家控制零影响 |
| **不会就问 AI** | 「小爱同学，为什么天空是蓝色的？」 | 小爱答不上来（命中「还不会」话术）时，自动交给 **DeepSeek** 补答一次 |
| **多轮深聊** | 「召唤 ChatGPT」/「召唤大模型」 | 进入 **ChatGPT / DeepSeek** 连续对话。模型说完一个需要你回答的问题才自动开麦，说「关闭」退出 |
| **跨房间点歌** | 「让展厅播放」→ 停顿几秒 → 补说歌名 | 通过 **Music Assistant + 落雪曲库** 搜歌，直接在指定房间的音箱播 |

---

## 💡 为什么不用“纯 HA 监听”方案？

只靠 Home Assistant 监听小爱问答记录再打断，往往**小爱已经开口抢答半句**，体验很割裂。

| 能力对比 | 传统 HA 轮询方案 | xiaoai-llm（本机接管） |
| --- | --- | --- |
| **小爱抢答问题** | 容易先播半句再被打断 | **本机读取最终识别结果**，命中后短暂静音，为 HA 留出接管窗口 |
| **音乐播放接管** | 容易和原生试听打架 | 协同停止原生试听与延迟续播，交由独立 Sendspin 播放器接管 |
| **多模型切换** | 通常只能绑死单一模型 | 语音口令随时切换 **ChatGPT / DeepSeek**，支持原生兜底补答 |
| **后台防杀恢复** | 进程被杀只能重启音箱 | 可选**独立恢复服务**，局域网网页随时看日志、一键拉起 |

### 完整接管流程：从开口到声音返回

```mermaid
flowchart TD
    U["用户说话"] --> N["小爱唤醒与语音识别"]
    N --> A["小爱原生处理普通请求"]
    A -->|成功| OK["小爱直接回答或执行，例如设闹钟"]
    N --> C["XiaoSeek 读取最终识别结果"]
    A -->|回复明确表示还不会| R["读取同一条原生问答记录"]
    C -->|命中召唤、会话、点歌或关闭| H["HA 按来源音箱和意图分流"]
    H -->|召唤大模型| D["DeepSeek 会话代理"]
    H -->|召唤 ChatGPT| G["ChatGPT 会话代理"]
    R --> F["HA 匹配原生失败话术并去重"]
    F -->|原问题| D
    D --> T["经来源音箱播报回复"]
    G --> T
    H -->|点歌| M["Music Assistant 查询落雪接入的曲库"]
    M --> S["目标音箱的 Sendspin 播放器"]
    H -->|关闭| X["结束会话并停止相应播放器"]
```

---

## 🛠️ 3 步快速开始

> [!IMPORTANT]
> 部署前需确保音箱已刷入**具备设备管理权限的兼容固件**；跨房间点歌需提前部署 **Home Assistant** 与 **Music Assistant（含落雪曲库）**。

1. **下载并安装客户端**：LX04 / X08E 安装对应 APK；S12A 使用 Linux ARMv7 原生安装包。
2. **写入本机配置**：按 [部署指南](docs/deployment.md) 配置音箱的 HA Webhook 与 Sendspin 地址。
3. **导入 HA 自动化**：使用 [自动化模板](home-assistant/speaker.package.yaml.in) 与渲染脚本接入你的实体与模型。

**原厂 S12A 还没有 SSH？** 先看[接 TTL、备份七个分区、刷写读回和第一次 SSH 登录](docs/s12a-stock.md)。

**让 AI 协助部署 S12A**：把[机器可读流程（原始 JSON）](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/docs/s12a-workflow.json)交给助手，并告诉它当前能否通过 SSH 登录、计划装一台还是两个房间。可以直接说：“从我的设备当前状态开始，按 JSON 的 `start` 和 `next` 查对应章节。逐步核对成功条件，最后列出实际通过的项目和仍缺的输入。” 流程中的文件路径均相对仓库根目录。

**S12A 用户可从[单机及跨房间复现指南](docs/s12a.md)开始。** 指南包含设备确认、只读备份、HA 实体配置、开机自启、下载校验和逐项实机验收。

### 安装包下载

| 机型 | 系统 | 语音客户端 | 独立恢复服务 (`1.1-public.1`，可选) |
| --- | --- | --- | --- |
| **小米 LX04** | Android 8.1 | [2.9-public.1 APK](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-LX04.apk) | [下载恢复服务](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-LX04-Recovery.apk) |
| **小米 X08E** | Android 9 | [3.5-public.1 APK](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-X08E.apk) | [下载恢复服务](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-X08E-Recovery.apk) |
| **小米 S12A** | LEDE ARMv7 | [3.5-public.7 Linux 安装包](packages/XIAOSEEK-S12A.tar.gz) · [SHA-256](packages/SHA256SUMS) | procd 开机启动与进程恢复 |

> [!NOTE]
> Android 公开包已完成构建与验签，路由与恢复服务已通过离线测试；公开版在上述两款固件上的重启恢复与播放听感仍待实机复验。
> 相关文档：[安装与验收](docs/deployment.md) · [恢复服务配置](docs/recovery.md) · [SHA-256 校验清单](apk/SHA256SUMS)

---

## 📂 文档与源码

- **设计细节**：[技术方案与时序图](docs/design.md) · [家庭记忆和语速](docs/history-and-speech-rate.md) · [工程踩坑与问题报告](docs/report.md)
- **核心代码**：[语音客户端 (Go + Java)](clients/) · [独立恢复服务](recovery/) · [HA 自动化模板](home-assistant/speaker.package.yaml.in) · [构建脚本](scripts/build-voice.sh)

## 🙏 致谢

感谢 Goldloli 和 XiaoSeek 贡献者公开 LX04 客户端与设备端语音接入经验，本项目在其基础上适配双机型并接入 HA；感谢 open-speaker-llm 在 S12A 上探索原生问答接续大模型的思路，为一次性补答提供了参考。
[XiaoSeek LX04](https://github.com/Goldloli/xiaoai-deepseek-lx04) · [小米 AI 音箱探索历程](https://github.com/open-speaker-llm/xiaomi_ai_llm/blob/main/docs/history/journey.md) · [来源与许可](NOTICE)
