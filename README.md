# 小爱不会答？让 DeepSeek 接着说。

**小爱说「这个我还不会」的时候，你不用再掏手机，把问题问第二遍。** XiaoSeek 可以让音箱接着说「原生小爱不懂，大模型来回答」，把你刚才的问题交给 DeepSeek，再用这台音箱把答案念出来。

这是给手里有 **小米 LX04 或 X08E**、已经在用 **Home Assistant** 的人做的改装。原来的小爱还在。你可以照常设闹钟，也可以点名和 ChatGPT 聊下去，或者让另一台音箱放自己曲库里的歌。

[查看部署指南](docs/deployment.md) · [下载 LX04 语音 APK](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-LX04.apk) · [下载 X08E 语音 APK](https://raw.githubusercontent.com/kevin249/xiaoai-llm/main/apk/XiaoSeek-X08E.apk)

## 站在音箱前，你可以这样用

| 你说 | 音箱怎么做 |
| --- | --- |
| **「设一个五分钟的计时器」** | 小爱照常执行。直接问问题，小爱能答也由它答。只有遇到已收录的「还不会」回复，才触发一次 DeepSeek 补答。 |
| **「召唤 ChatGPT」** | 这一轮由 ChatGPT 回答，你可以接着追问。想找 DeepSeek 就说「召唤大模型」。两个代理分别在 HA 中配置。 |
| **「让展厅播放……」** 停几秒，**「风的来信」** | 它等你补全歌名，再从落雪接入的曲库找整首。曲名里的「的」会保留，Music Assistant 把音轨交给你指定的音箱。 |
| **「关闭」** | 结束当前模型会话，或停止音乐。停止点歌时同时处理原生播放器和 HA 播放器，防止小爱的试听稍后又响起来。 |

「展厅」是可修改的音箱称呼，《风的来信》是虚构示例。能播放哪些歌取决于自己的曲库。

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
