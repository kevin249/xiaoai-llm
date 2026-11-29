# 小爱音箱接入 Home Assistant

在小米 LX04 和 X08E 上保留原生小爱的唤醒和语音识别。用户可以用两条口令选择模型，用同一套 Home Assistant（HA）自动化点歌，也可以让 DeepSeek 在小爱明确表示「还不会」时补答一次。

| 用户怎么说 | 谁来处理 |
| --- | --- |
| 召唤大模型 | HA 把本次会话交给 DeepSeek |
| 召唤 ChatGPT | HA 把本次会话交给 ChatGPT |
| 播放……《风的来信》 | 客户端等用户补全歌名，HA 经 Music Assistant 搜索并交给目标音箱 |
| 关闭 | 结束当前模型会话，停止目标音箱的音乐，抑制原生播放器延迟续播 |

上表使用虚构歌名。日常问答仍可由小爱处理。两条模型通路各用 HA 中配置的会话代理，模型名称和服务凭据均由部署者在 HA 中设置。

## 阅读与下载

- [项目报告](docs/report.md)记录了两种机型遇到的问题、处理方式和验证边界。
- [技术方案与流程图](docs/design.md)说明模型选择、点歌接管、跨音箱目标和一次性补答。
- [部署与验收](docs/deployment.md)说明如何配置 HA、安装对应的 APK、核验签名并观察实机行为。
- **公开版 2.8-public.1** · [LX04 APK](apk/XiaoSeek-LX04.apk) · [X08E APK](apk/XiaoSeek-X08E.apk) · [SHA-256 校验清单](apk/SHA256SUMS)
- [客户端源码](clients/) · [HA 自动化模板](home-assistant/speaker.package.yaml.in) · [客户端构建脚本](scripts/build-voice.sh)

两份 APK 均已从公开源码构建并通过 Android 签名校验。本次发布没有将公开版安装到实机上。实际使用还需配置本地 HA 实体、曲库和客户端权限。

## 致谢

感谢 Goldloli 和 XiaoSeek 的贡献者公开 LX04 客户端及设备端语音接入经验。本项目从其工作出发，保留来源声明，并将两种机型的适配和 HA 路由整理为可独立配置的版本。[XiaoSeek LX04](https://github.com/Goldloli/xiaoai-deepseek-lx04) · [来源与许可](NOTICE)

感谢 open-speaker-llm 项目记录在 S12A 上保留原生唤醒、利用原生问答记录让大模型接续回答的探索过程。该记录为本项目设计「小爱还不会」补答提供了参考。[小米 AI 音箱探索历程](https://github.com/open-speaker-llm/xiaomi_ai_llm/blob/main/docs/history/journey.md)
