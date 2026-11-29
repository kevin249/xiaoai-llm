# 改装小米 LX04 / X08E，让小爱照常用，双模型随时聊，落雪跨房间播歌

用 XiaoSeek 把旧音箱接入 Home Assistant（HA），开口就能做三件事。

- **照常叫小爱。** 说「设一个五分钟的计时器」，还是小爱来执行。日常问题它能答就自己答，遇到已收录的「还不会」回复，才把原问题交给 DeepSeek 补答一次。
- **随时找 ChatGPT 或 DeepSeek 多轮对话。** 说「召唤 ChatGPT」找 ChatGPT，说「召唤大模型」找 DeepSeek。问完「潮汐是怎么形成的」，可以直接追问「那为什么每天的时间不一样」，用完说「关闭」。
- **在这个房间点歌，让另一个房间播。** 对眼前的音箱说「让展厅播放」，停几秒再补歌名。HA 会通过 Music Assistant 从你接入的落雪曲库找歌，交给展厅那台音箱播放。「展厅」可以换成你配置的房间名。

[查看部署指南](docs/deployment.md) · [下载 LX04 语音 APK](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-LX04.apk) · [下载 X08E 语音 APK](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-X08E.apk)

## 为什么只靠 HA 容易听到小爱抢答？

如果只让 HA 监听问答记录、转发给模型，再把答案送回音箱，小爱仍会按原流程开口。等 HA 收到记录时，原生回复可能已经播出来了。即使随后发出停止指令，也收不回已经听到的那半句话。

XiaoSeek 在**音箱本机**读取最终识别结果。识别到模型召唤或会话中的追问时，客户端可以先短暂静音，给 HA 留出接管时间，再恢复声音播报回答。点歌时，客户端和 HA 还会配合停止原生试听，让指定音箱播放落雪曲库里的歌曲。播放中说「关闭」，HA 会同时停止目标音箱上的原生播放器和 Music Assistant 播放器。[查看接管流程图](docs/design.md)

## 选对安装包

**先装语音客户端**，按指南连接自己的 HA。点歌还需要 Music Assistant 和已接入的曲库。**独立恢复服务可选**，适合希望在语音客户端被系统强停后，通过局域网页面查看相关日志、点一下重新启动的人。

| 机型 | 语音客户端 · 2.8-public.1 | 独立恢复服务 · 1.1-public.1 |
| --- | --- | --- |
| LX04 · Android 8.1 | [下载客户端](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-LX04.apk) | [下载恢复服务](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-LX04-Recovery.apk) |
| X08E · Android 9 | [下载客户端](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-X08E.apk) | [下载恢复服务](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-X08E-Recovery.apk) |

部署需要已具备设备管理权限的兼容固件。公开包已构建并验签，路由与恢复服务通过离线测试。公开版在这两款固件上的重启恢复和播放听感仍待实机复验。[安装与验收](docs/deployment.md) · [恢复服务配置](docs/recovery.md) · [SHA-256 校验清单](apk/SHA256SUMS)

## 看实现

- [带流程图的技术方案](docs/design.md)画出了原生成功、一次性补答、主动召唤和音乐接管的不同路径。
- [项目报告](docs/report.md)记录了抢答、停顿点歌、跨音箱误播和延迟续播的处理方式。
- [语音客户端源码](clients/) · [恢复服务源码](recovery/) · [HA 自动化模板](home-assistant/speaker.package.yaml.in) · [APK 构建脚本](scripts/build-voice.sh)

## 致谢

感谢 Goldloli 和 XiaoSeek 的贡献者公开 LX04 客户端与设备端语音接入经验，本项目在其基础上适配两种机型并接入 HA。感谢 open-speaker-llm 记录 S12A 上从原生问答接续大模型的探索过程，为一次性补答设计提供了参考。[XiaoSeek LX04](https://github.com/Goldloli/xiaoai-deepseek-lx04) · [小米 AI 音箱探索历程](https://github.com/open-speaker-llm/xiaomi_ai_llm/blob/main/docs/history/journey.md) · [来源与许可](NOTICE)
