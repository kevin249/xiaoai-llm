# 原厂 S12A 从串口到第一次 SSH

手里只有原厂音箱、电脑和 USB-TTL 时，从第 1 步开始。能否走到第一次 SSH，取决于你是否有适配**本机板型、启动槽和登录凭据**的维护固件，或已经能通过串口登录厂商提供的维护系统。前两步可以在没有 SSH 时完成。仓库里的 `XIAOSEEK-S12A.tar.gz` 是 Linux 应用安装包，应在第一次登录后安装。

**已核实的镜像。** 本项目实机使用的 `system0_ssh_xiaoseek_key3.img` 为 33,554,432 字节，文件及实机 system0 整分区读回的 SHA-256 均为 `f17dde547baf1a1735cc7cb7832bcbb9381f0b8a57f8ca94d0b526bd763fc81d`。该 SquashFS 内预置了作者电脑的 SSH 公钥，适用于那一台设备的维护。仓库目前没有可让新用户使用自己密钥首次登录的通用系统镜像。普通零售固件恢复包是否开放 SSH，取决于其发布说明。

## 1. 接 TTL，先验证收、再验证发

准备可选择逻辑电平的 USB-TTL、匹配主板插座的转接线、音箱原配电源，以及能保存原始文本日志、发送 XMODEM 的串口终端。上游拆机者记录的产品型号为 MDZ-25-DA，系统代号 S12A，板上有白色三针插座。用照片定位插座，用自己板子的丝印、板图或测量确认 GND、TX、RX 和信号电平。不同方向看同一个插头时，左右会颠倒。[拆机者的板照与硬件标识](https://github.com/open-speaker-llm/xiaomi_ai_llm/blob/main/docs/reference/hardware.md)

| USB-TTL 端 | 音箱主板端 | 作用 |
| --- | --- | --- |
| GND | GND | 两端共地 |
| RXD | TX | 读音箱的启动输出 |
| TXD | RX | 向终端输入命令 |
| VCC、5V、3V3 电源针 | 悬空 | 音箱使用原配电源 |

1. 断开音箱电源并拔下 USB 转接器。先确认逻辑电平，接好 GND 和转接器 RXD。USB 转接器设为与主板相符的 **TTL 电平**；RS-232 接口和 5 V TX 输出都不适合直接接这个插座。本项目没有实测所有批次的针序或电平。
2. 插入 USB，Windows 设备管理器中找新增的 COM 口。选择 Serial、**115200、8 位、无校验、1 个停止位、无流控**。关闭本地回显和时间戳，然后给音箱上电。能看到连续可读的 U-Boot/Linux 文本才算接收正常。乱码先检查波特率、地线和电平。
3. 再断电、拔 USB，接好转接器 TXD，上电。实测 U-Boot 2015.01 在倒计时时提示可按 Enter，按一次后出现 `s12#`。输入 `help` 并看到回显和帮助，才算双向通信正常。看到 `login:` 表示 Linux 已经启动；需要维护账号时使用设备自己的凭据。
4. 先记录 `version`、`printenv boot_part`、分区表和 NAND 报告。分区表用当前 `help` 中提供的命令，或保存 Linux 启动时列出的地址范围。只读取需要的环境变量，完整串口日志保存在自己的电脑上。

## 2. 没有 SSH 时，逐个分区备份

下表来自本项目实机的启动记录。所有长度均为**字节**；U-Boot 数量参数通常用十六进制。七个命名分区共 122 MiB，bootloader 和 tpl 之间还有地址间隙。七个 .img 只代表列出的分区主数据，不能当作连续的 128 MiB 原始 NAND 或 OOB 备份。

| 分区 | 样机起始偏移 | 长度（十六进制） | 文件应有字节数 |
| --- | --- | --- | ---: |
| bootloader | 0x00000000 | 0x00200000 | 2097152 |
| tpl | 0x00800000 | 0x00800000 | 8388608 |
| boot0 | 0x01000000 | 0x00800000 | 8388608 |
| boot1 | 0x01800000 | 0x00800000 | 8388608 |
| system0 | 0x02000000 | 0x02000000 | 33554432 |
| system1 | 0x04000000 | 0x02000000 | 33554432 |
| data | 0x06000000 | 0x02000000 | 33554432 |

**有已授权的恢复系统时**，优先使用该系统的分区导出功能；保持 data 卷卸载，以便两次读取的内容稳定。已有 SSH 的读者可直接使用[逐分区备份工具](../scripts/s12a-backup.py)。

**只有可交互的 U-Boot 时**，以下是命名分区读取和串口文本导出方法。先用 `help nand`、`help md`、`bdinfo` 和该板维护资料确认 NAND 按分区名读取的语法、坏块处理和一段完整可用的 RAM 缓冲区。不能从另一台机器照抄 RAM 地址；系统分区需要连续 32 MiB，须避开引导程序、栈和设备树。若无法确认缓冲区或本版本读命令是否会跨越分区尾部，先使用适配该板型的恢复工具。

1. 在电脑建立私有备份目录，每次只捕获一个分区。以 system0 为例，以下 `RAM` 要替换为已确认的 RAM 地址。输入 `nand read RAM system0 0x02000000`。只有返回成功且读取字节数正好为 33,554,432 时才继续。其他分区逐项代入表中的**名称和长度**。
2. 单独打开一份终端原始文本日志，执行 `md.b RAM 0x02000000`；等待完整的地址/字节输出结束、重新出现 `s12#` 后关闭日志。使用按字节显示的 `md.b`，保存 ASCII/UTF-8 原始输出，关闭时间戳、翻页和滚屏行数限制。用保存到文件的终端日志，复制可见窗口会漏行。115200 下仅一个 32 MiB 分区的十六进制文本输出就可能需要数小时。
3. 用 [TTL 日志转换工具](../scripts/s12a-ttl-image.py) 在电脑还原二进制 .img。工具只读取本地日志，逐行核对地址、每行的 16 个字节、总长度，再计算 SHA-256。将下例中的 `RAM_HEX` 替换为上一步的十六进制地址，输出放在支持硬链接的本地文件系统（如 NTFS）。需要 Python 3.8 或更高版本。

~~~powershell
python scripts/s12a-ttl-image.py system0 system0-pass1.log system0.img --ram RAM_HEX
~~~

4. **重新从 NAND 读取**同一个分区，另存第二份 `md.b` 输出。把第一份 .img 的 SHA-256 传入下列命令。换成新的输出路径，成功得到两个等长、同散列的文件后，把分区名、长度和 SHA-256 加入自己的清单。对七个分区逐项执行。在电脑上多算一次同一文件的散列，无法发现读取了错误的分区。

~~~powershell
$firstHash = (Get-FileHash -Algorithm SHA256 -LiteralPath .\system0.img).Hash
python scripts/s12a-ttl-image.py system0 system0-pass2.log system0-pass2.img --ram RAM_HEX --sha256 $firstHash
~~~

实测记录曾在 data 的起始位置报告出厂坏块。遇到 ECC 失败、跳过坏块后有效长度不足、分区尾越界、断行或散列不一致，应保留报错记录，改用理解该 NAND 坏块映射的恢复环境读取。截短、补零或从相邻分区凑齐长度都会破坏备份。含配网、密钥或账号数据的日志和镜像保存在自己的备份介质上。

## 3. 刷写前就确定第一次登录用哪把钥匙

准备**镜像发布者明确支持**的板型、固件版本、分区格式、目标槽和首次登录方式。整分区 raw system 镜像、OTA 更新包、带 OOB 的 NAND dump 和 XiaoSeek 安装包不能互换。厂商恢复工具要求 OTA 容器时，按该工具的格式使用。先对下载物计算 SHA-256，并与发布者提供的值比较。

如果维护固件支持在正常配置流程中登记 SSH 公钥，可以先在自己的电脑上生成专用密钥，给私钥设置口令。文件名取一个尚不存在的名字。仅将 .pub 公钥交给该固件的配对或配置流程，保存好私钥与已登记的公钥指纹。如果维护系统签发一次性初始密码，则按其说明首次登录后再登记自己的公钥。无法确定管理员账号和受信任密钥时，先解决这个条件再写闪存。

~~~powershell
ssh-keygen -t rsa -b 3072 -f "$env:USERPROFILE\.ssh\s12a_owner"
ssh-keygen -lf "$env:USERPROFILE\.ssh\s12a_owner.pub" -E sha256
(Get-Item -LiteralPath .\system-for-my-board.img).Length
Get-FileHash -Algorithm SHA256 -LiteralPath .\system-for-my-board.img
~~~

## 4. 传输、写入和读回是三次独立检查

此段针对**已经有匹配镜像和可用首次登录方式**的读者。实测样机上 boot0 挂载 system0，boot1 挂载 system1；两份 boot 内核不同。将 system0 的文件改名为 system1，或简单调换槽位，并不能证明兼容。为新镜像选择其说明明确支持的目标，保留已验证能启动的另一槽或可还原备份。镜像目标若与现有可用槽冲突、又缺少恢复条件，在擦除前停止。

1. **电脑 → RAM。** 对支持原始分区镜像和 `loadx` 的维护控制台，按板型确认的装载地址执行 `loadx RAM 115200`。收到 XMODEM 握手提示后，在终端选“发送文件 → XMODEM”发送原始 .img。待返回提示符，用 `printenv filesize` 核对实际接收字节数。若 U-Boot 带 SHA-256，对 RAM 中**相同字节范围**计算 SHA-256 并与电脑源文件比较；否则可在写前用第 2 步的 RAM 导出方法与源文件比对。如果传的是完整 32 MiB 系统镜像，十六进制长度应为 `02000000`。[U-Boot 的 loadx 定义](https://docs.u-boot.org/en/latest/usage/cmd/loadx.html)
2. **RAM → 目标分区。** 按该镜像配套的维护流程选择“擦除并写入”指定的**命名系统分区**，再核对界面回显的分区名、大小和映射。实测 U-Boot 对应的是 `nand erase.part` 和 `nand write` 两个动作，具体参数以本板 `help nand` 和镜像的刷写说明为准。保持原配电源稳定，等待写完并记录返回状态与实际字节数。出现坏块、短写或错误时保留现场，暂缓切换启动槽。
3. **目标分区 → 电脑。** 从刚写入的 NAND 分区重新读取到另一段已确认安全的 RAM，或按维护工具的独立 readback 功能导出。本次只做读操作，检查其完成状态及精确长度。若沿用第 2 步的串口方式，导出日志再运行下例，用源镜像的 SHA-256 作为期望值。RAM 中刚刚上传的旧数据和写入成功提示，均不能证明 NAND 读回一致。

~~~powershell
$sourceHash = (Get-FileHash -Algorithm SHA256 -LiteralPath .\system-for-my-board.img).Hash
python scripts/s12a-ttl-image.py system0 system0-after-write.log system0-readback.img --ram READBACK_RAM_HEX --sha256 $sourceHash
~~~

上例假设实际目标为 system0，刷 system1 时相应改用 system1。若发布物是短于分区的有效载荷，须按其发布说明处理填充和校验范围；仓库的转换工具按表中**整个分区**核验。

4. **首启。** 读回通过后，使用该板支持的启动槽选择流程启动匹配的 boot 槽。先保留 TTL，记录启动日志里的 `Booting from boot0` 或 `Booting from boot1`、根文件系统挂载和网络就绪。若要改默认槽，先确认新槽真正能启动，再持久保存；启动失败时用保留的原槽或原始备份按维护流程恢复。

## 5. 第一次 SSH 和 XiaoSeek

在路由器 DHCP 租约里按音箱实际 MAC 找到地址。通过串口维护界面或可信的配置记录核对**音箱 SSH 主机密钥指纹**。它用于确认连的是自己的音箱；第 3 步的用户公钥指纹则用来确认谁可以登录。这两种指纹用途不同。

在管理电脑的 OpenSSH 配置（Windows 通常为 `%USERPROFILE%\.ssh\config`）为这台设备建别名。下面的 `192.0.2.10` 是示例地址，改成实际租约；User 填维护固件提供的管理员账号。第一次连接手工核对显示的主机指纹再接受。

~~~text
Host s12a
    HostName 192.0.2.10
    User root
    IdentityFile ~/.ssh/s12a_owner
    IdentitiesOnly yes
    StrictHostKeyChecking ask
~~~

~~~powershell
ssh s12a "id -u; micocfg_model; fw_env -g boot_part; cat /proc/mounts"
~~~

实测机型应返回 `S12A`，root 的 UID 为 0。旧 Dropbear 若报主机密钥算法无法协商，可只在此别名下加入 `HostKeyAlgorithms +ssh-rsa`；若自己的 RSA 公钥已正确登记但客户端报用户签名算法不兼容，再加入 `PubkeyAcceptedAlgorithms +ssh-rsa`。超时先查 IP 和网络；`Connection refused` 查 SSH 服务是否启动；`Permission denied (publickey,password)` 则核对管理员账号及本机密钥登记情况。曾接受过不同主机指纹时，先用串口重新核实音箱身份。

随后按 [S12A 安装、HA 配置与验收](s12a.md) 完成配置。**先校验应用包，再传入 /tmp，最后在包目录运行 install.sh。** 该指南提供 Linux/WSL 的原始二进制传输命令；Windows PowerShell 的文本管道不适合传 .tar.gz。安装后核对 `launch.sh -check`、procd 的 running 状态，再测试一句原生问题、一次大模型补答和一首完整歌曲。确认拔掉 TTL 后能通过 SSH 管理，最后在空闲时重启，复查启动槽、SSH 与服务自启。

**验证范围。** 项目已在一台 S12A 上取得分区备份、核对系统镜像读回、登录 SSH，并验证安装及服务自启。本页串口文本转换工具使用样例数据验证了漏行、重复行和散列错误；这次整理期间没有在第二台全新零售机上重做刷写。不同板次的电平和启动资料、适配的管理固件和首次登录凭据仍需逐机核对。
