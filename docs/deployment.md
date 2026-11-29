# 部署与验收

## 1. 准备 Home Assistant

准备两个可独立调用的会话代理，分别连接 DeepSeek 和 ChatGPT，在 HA 的对应集成里填写服务凭据并选择该账户可用的模型。为每台音箱准备 Xiaomi Miot 的原生播放器、原生对话记录传感器、文字播报实体，以及 Music Assistant 的 Sendspin 播放实体。对话传感器需要提供同一条问答的 `content`、`answers` 和 `timestamp` 属性。缺少这些属性时，原生补答无法工作。

音乐自动化面向已接入落雪曲库的 OpenSubsonic 来源。曲库需要支持模板使用的 `local:` 和 `online:` 搜索前缀。部署者应先在 Music Assistant 验证这些查询能返回含来源 URI 的曲目，并确认目标播放器可用。模板支持单台或成对生成。仅部署 S12A 可直接按 [S12A 复现指南](s12a.md) 操作。

1. 把[实体映射示例](../examples/ha.example.json)复制到仓库以外，填入自己的两个代理、曲库来源标识、每台音箱的实体和口语称呼。原生实体与 Sendspin 实体要分别填写。
2. 执行 `python scripts/render-ha.py /path/to/private-mapping.json`。把生成的两个 UTF-8 YAML 文件放入 HA 已启用的 packages 目录。首次接入时，可先完成第 2 节，让播放器在 Music Assistant 注册，再核对实体映射。如果尚未启用，可以在现有 `homeassistant` 配置下加入 `packages: !include_dir_named packages`。
3. 在 HA 的 `secrets.yaml` 中设置三个条目。为 `xiaoseek_speaker_a_webhook` 和 `xiaoseek_speaker_b_webhook` 分别生成不同的随机 webhook 标识。`xiaoseek_music_assistant_entry` 填写 Music Assistant 在 HA 的配置条目标识。
4. 检查 HA 配置后加载 packages。确认每台音箱生成了五条自动化。原生补答会检查本机模型自动化的运行状态，因此请保留自动生成的实体 ID，或同步更新引用。

## 2. 安装对应机型的客户端

在已具备设备管理权限的 LX04 或 X08E 上进行。两个 APK 均为 ARMv7，分别按 LX04 的 Android 8.1（API 27）和 X08E 的 Android 9（API 28）固件接口适配。APK 能安装到某个版本，并不能证明该固件音频接口兼容。先用[校验清单](../apk/SHA256SUMS)核对文件。以下示例适用于已授权且仅连一台设备的调试环境。

| 机型 | 下载 | 包名 | 最低 Android API |
| --- | --- | --- | --- |
| LX04 | [XiaoSeek-LX04.apk](../apk/XiaoSeek-LX04.apk) | `cn.xiaoseek.lx04` | 27 |
| X08E | [XiaoSeek-X08E.apk](../apk/XiaoSeek-X08E.apk) | `cn.xiaoseek.x08e` | 28 |

从仓库根目录可执行以下检查和安装。示例使用 LX04。部署 X08E 时将文件名和包名换成上表对应项。

```sh
sha256sum -c apk/SHA256SUMS
apksigner verify --print-certs apk/XiaoSeek-LX04.apk
adb install -r apk/XiaoSeek-LX04.apk
adb shell pm grant cn.xiaoseek.lx04 android.permission.READ_LOGS
```

覆盖安装需要原有程序的包名、签名和版本满足 Android 更新条件。将[客户端配置示例](../examples/bridge.example.json)保存为 UTF-8 的 `bridge.json`，使用已有设备管理方式写入对应应用私有目录的 `files/bridge.json`，确保应用能读取。首次部署需要这一配置步骤。占位域名仅用于说明格式。

| 字段 | 本地应填写的值 |
| --- | --- |
| `webhook` | 对应音箱的完整 HA webhook URL，末段与该音箱的 HA secret 一致 |
| `sendspin` | 当前 Music Assistant 实际提供的 Sendspin WebSocket 地址，含实际端口和路径 |
| `player_id` | 该音箱固定且唯一的播放器标识，与另一台区分 |
| `peer_room` | **另一台**音箱在 HA 映射中的口语称呼。留空关闭跨音箱识别 |

启动入口可用 `adb shell am start -n cn.xiaoseek.lx04/.Start`。允许该应用在当前固件中后台运行，然后分别检查前台服务、Sendspin 播放器在线状态和 HA 自动化。密钥和部署映射只保存在自己的配置中。调试日志可能包含实际语音文本，分享问题时只摘录去标识的事件类型和先后顺序。

如果还需要在语音客户端被强停后通过 Wi-Fi 查看日志和请求启动，请另装对应机型的[独立恢复服务](recovery.md)。其配置文件和日志权限属于恢复包。

## 3. 在本地重建 APK

[构建脚本](../scripts/build-voice.sh)适用于 Linux x86-64 或 WSL。准备 Go 1.24 或更高版本、JDK、Android API 28 的 android.jar、Android NDK（包含 ARMv7 的 API 27 和 28 编译器）、aapt、D8、apksigner、Java-WebSocket 1.5.7 和 slf4j-api 1.7.36。将 `aapt` 和 `apksigner` 加入 PATH，按脚本开头列出的变量提供各依赖路径。签名使用自己的 `SIGNING_STORE` 和 `SIGNING_PASS`，私钥保存在本地。

```sh
sh scripts/build-voice.sh LX04
sh scripts/build-voice.sh X08E
```

脚本将签名后的文件写入 `apk/`。使用自己的签名构建时，应沿用自己部署所用的签名以支持后续覆盖更新。

## 4. 实机验收

由使用者开口，观察方只读事件和播放器状态。以下均为测试场景，问题和曲名可以换成自己的样例。

| 操作 | 通过条件 |
| --- | --- |
| 分别召唤两个模型，并对每个模型追问一次 | HA 轨迹出现正确的代理，追问沿用当前会话标识，音箱只播一份回答 |
| 说「播放」，停几秒后补说一个含「的」的完整歌名 | 等待期间不产生曲目查询。第一次查询含完整歌名，开始播放后倾听界面退出 |
| 选一首已知时长的歌，播放到自然结束 | 目标播放器进度到达曲末，期间原生播放器没有接回，实际听感无试听叠音 |
| 点一首曲库中没有的歌 | 原生试听先停止，然后提示搜索结果。无迟到的原生音乐 |
| 播放中说「关闭」，另在模型会话中说「关闭」 | 播放时两个播放器均停止，十几秒后仍无续播。会话中关闭后停止追问 |
| 在一台音箱上明确指定另一台点歌 | 请求携带正确目标，目标的 Sendspin 播放器有进度，来源音箱没有误播 |
| 小爱返回已收录的「还不会」话术 | HA 只转发同条记录的原问题，先说约定提示再补答一次。重复记录无第二次补答 |
| 重启后查看服务状态 | 不手动打开应用也能看到启动记录和播放器重新上线。另行记录系统强停后的实际表现 |
