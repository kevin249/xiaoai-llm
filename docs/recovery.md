# 通过局域网查看日志、启动 XiaoSeek

恢复服务有独立包名和进程。语音客户端被系统强停后，只要恢复服务本身还在运行，就能通过页面读取与 XiaoSeek 有关的系统事件，并请求启动本机对应的语音客户端。网页只展示最近 200 条经过筛选的事件，没有命令输入框。语音、歌曲和模型调用均由语音客户端负责。

| 机型 | 独立恢复 APK | 包名 | 启动组件 |
| --- | --- | --- | --- |
| LX04 | [下载](../apk/XiaoSeek-LX04-Recovery.apk) | `cn.xiaoseek.lx04.recovery` | `cn.xiaoseek.lx04.recovery/cn.xiaoseek.lx04.Start` |
| X08E | [下载](../apk/XiaoSeek-X08E-Recovery.apk) | `cn.xiaoseek.x08e.recovery` | `cn.xiaoseek.x08e.recovery/cn.xiaoseek.x08e.Start` |

## 准备本地地址

从[配置示例](../examples/recovery.example.json)复制一份，命名为 `recovery.json`，用 UTF-8 保存到仓库外。每台音箱各写一份。

| 字段 | 要填的内容 |
| --- | --- |
| `listen` | 这台音箱的实际 Wi-Fi 局域网 IPv4 和固定 TCP 端口，两者之间用冒号连接 |
| `subnet` | 允许访问的本地私有 IPv4 网段，采用 CIDR 格式，斜杠前填写网络地址 |
| `gateway` | 同网段的路由器地址，来自这个地址的请求会被拒绝 |

服务只绑定配置的地址，并检查请求来源、Host 和网页启动操作的 Origin。配置缺失、仍含占位符或无效时，服务不会开放端口。合法来源的局域网设备均可使用，页面没有账号。不要将此端口发布到外网或经反向代理转发。建议给音箱配置 DHCP 地址保留，实际地址变动后要更新本地配置。

## 安装和升级

1. 先安装同机型的[语音客户端](deployment.md)。恢复服务 **1.1-public.1** 使用独立的应用私有目录。旧版把地址编进 APK，升级时也需要准备 `recovery.json`。要缩短中断时间，可以在覆盖升级前放好配置。
2. 在已授权的调试连接中安装对应恢复 APK，并给**恢复包**授予 `android.permission.READ_LOGS`。以下以 LX04 为例。

```sh
adb install -r apk/XiaoSeek-LX04-Recovery.apk
adb shell pm grant cn.xiaoseek.lx04.recovery android.permission.READ_LOGS
```

3. 用已有的设备管理权限将文件放进恢复包的私有目录 `/data/user/0/<恢复包名>/files/recovery.json`。文件所有者应为该恢复应用，权限为 0600。不要放进语音客户端目录。下面的 Bash/WSL 示例适用于已有经授权管理员 shell、且只连接一台设备的环境。它从标准输入读取本机文件，在同一目录内完成替换。X08E 请将包名替换为上表对应项。

```sh
adb shell -T 'set -eu
pkg=cn.xiaoseek.lx04.recovery
app=/data/user/0/$pkg
dir=$app/files
uid=$(stat -c %u "$app")
gid=$(stat -c %g "$app")
if [ ! -d "$dir" ]; then
  mkdir -m 700 "$dir"
  chown "$uid:$gid" "$dir"
fi
umask 077
tmp=$(mktemp "$dir/.recovery.XXXXXX")
trap "rm -f \"$tmp\"" EXIT
cat > "$tmp"
chown "$uid:$gid" "$tmp"
restorecon "$dir" "$tmp"
mv "$tmp" "$dir/recovery.json"' < recovery.json
```

4. 用 `adb shell am start -n cn.xiaoseek.lx04.recovery/cn.xiaoseek.lx04.Start` 首次启动，并在固件后台设置中允许恢复服务运行。服务启动时读取配置。配置无效时约每 10 秒重试。替换一份正在生效的配置后，重新启动恢复包以立即应用。例如先执行 `adb shell am force-stop cn.xiaoseek.lx04.recovery`，再执行本步的启动命令。

## 静默验收

1. 用同网段电脑打开 `http://<listen>/`，其中 `<listen>` 替换为配置里的完整地址和端口。访问 `/logs` 可看纯文本。确认页面显示正确机型。缺少系统事件时，先核对恢复包的日志读取权限。
2. 在允许中断语音客户端时，仅强停**语音包**，例如 `adb shell am force-stop cn.xiaoseek.lx04`。通过 Wi-Fi 刷新恢复页，确认记录中出现对应包的停止事件。
3. 点一次「启动 XiaoSeek」，再刷新日志。启动请求发出和语音服务真正上线是两个检查点，应同时看到进程启动记录及客户端恢复在线。全程无需说话或播放音乐。
4. 在方便时重启音箱，拔下 USB，仅通过 Wi-Fi 重复检查。若恢复服务本身被系统强停，需要先从设备管理入口重新启动它。

## 构建和验证

[源码](../recovery/)包含共用 Go 服务与各机型的 Android 适配。开机接收器、启动入口和恢复任务复用各自语音客户端里的 Java 源文件。恢复 APK 使用 Go、Android SDK、NDK 和本地签名材料。构建环境见[部署指南](deployment.md)。

```sh
sh scripts/build-voice.sh LX04 recovery
sh scripts/build-voice.sh X08E recovery
(cd recovery && go test ./... && go test -ldflags="-X main.model=X08E" ./...)
apksigner verify --print-certs apk/XiaoSeek-LX04-Recovery.apk
apksigner verify --print-certs apk/XiaoSeek-X08E-Recovery.apk
sha256sum -c apk/SHA256SUMS
```

发布时已检查两款 APK 的签名、机型对应关系和校验值，并用离线请求验证了局域网来源筛选、跨站拒绝、日志过滤和固定启动操作。上面的实机步骤供部署者在自己的固件上验收。
