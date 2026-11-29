# 小米 LX04 新固件（2.42.118）开启认证 Root ADB 与旧固件 Wi-Fi 兼容性说明

本文记录小米小爱触屏音箱 **LX04** 从旧固件升级到官方最终稳定版 **2.42.118** 的原因，以及在 **Windows + WSL** 环境下通过 MTK BROM 底层修补开启认证 Root ADB 的完整实操过程与踩坑记录。

---

## 1. 为什么要从旧固件升级到 2.42.118？

* **旧固件 Wi-Fi 不兼容导致反复重启**：
  早期固件（如 `2.30.4` 等）自带的 Wi-Fi 驱动与较新的无线路由器特性（如 WPA2/WPA3 混合加密、Wi-Fi 6 / 802.11ax、PMF 管理帧保护或特定频宽/漫游机制）存在兼容性问题，容易在连接或运行过程中出现无线驱动异常，进而触发系统看门狗或异常重启。
* **升级 2.42.118 后的变化**：
  官方最终版固件 `2.42.118`（如 `payload_2.42.118_561d4.bin`）修复了旧版系统的 Wi-Fi 稳定性问题，但原厂系统本身高度封闭：
  * 设置中**没有**“开发者选项 / USB 调试”开关（连点版本号无效）。
  * 原厂 `adbd` 仅读取根目录 `/adb_keys`（不读取 `/data/misc/adb/adb_keys`），且 `MiSystemUI` 没有常见 USB 调试授权弹窗。
  * 默认仅开放 Accessory USB 模式，不开放 ADB。

因此需要保留 2.42.118 系统内核与驱动，仅通过 MTK BROM 底层解锁 `seccfg` 并修补活跃槽位的 `boot` 分区来开启**带公钥认证的 Root ADB**。

---

## 2. 准备工作（Windows + WSL）

1. **拉取 `mtkclient`（固定版本）与 Python 依赖**：
   * 仓库：`bkerler/mtkclient`，检出固定提交 `7cb40e727727dfe3faa065eefb29b16ed29bbdf1`。
   * 安装依赖：`pyusb`、`pycryptodome`、`pycryptodomex`、`colorama`、`pyserial`、`dissect.extfs`、`dissect.util`。
2. **Windows USB 驱动（关键）**：
   * 安装 `UsbDk`（如 `UsbDk_1.0.22_x64.msi`）。**安装后若 `UsbDkController -n` 未列出连接在主板 USB 控制器（如 AMD USB 控制器）上的设备，需重启一次电脑**，让 `UsbDk` 过滤驱动挂载到所有 USB 控制器。
   * 在 `mtkclient/mtkclient/Library/Connection/usblib.py` 中启用 `USE_USBDK`（取消 `self.backend.lib.libusb_set_option(self.backend.ctx, 1)` 的注释），并使用 64 位 `libusb-1.0.dll`。
   * > **说明**：Windows 默认串口驱动（`COMx`）不支持 `mtkclient` 的 Kamakiri 控制传输，必须走 `libusb + UsbDk` 才能绕过 DAA 保护。
3. **Magisk 与 `magiskboot`**：
   * 准备 `Magisk-v30.7.apk`（SHA-256: `e0d32d2123532860f97123d927b1bb86c4e08e6fd8a48bfc6b5bee0afae9ebd5`）。
   * 从 APK 中提取 `lib/x86_64/libmagiskboot.so`（重命名为 `magiskboot` 在 WSL 中运行），以及 `lib/armeabi-v7a/` 下的 `libmagiskinit.so`、`libmagisk.so`、`libinit-ld.so` 和 `assets/` 下的 `stub.apk`、`boot_patch.sh`。
4. **本机 ADB 密钥**：
   * 确认本机存在 `%USERPROFILE%\.android\adbkey` 与 `adbkey.pub`。

---

## 3. 进入 BROM 并备份关键分区

LX04 **没有内置电池**，仅插 Micro-USB 数据线不会通电启动，进入 BROM（`VID_0E8D&PID_0003`）的操作顺序为：

1. 先接好 Micro-USB 数据线到电脑（音箱先断电）。
2. 先在电脑端启动 `mtkclient` 监听等待（BROM 无握手约 10 秒后会超时重启进系统）。
3. **按住音箱“音量＋”键不放**，再插上 DC 电源线通电（保持按住 2～3 秒）。

连接成功后，先读取 GPT 确认分区表，并备份关键分区到 `backups/`：
* `seccfg`、`para`、`boot_a`、`boot_b`、`lk_a`、`lk_b`、`nvram`、`proinfo`

通过读取 `para` 分区偏移 `0x800` 的槽位元数据确认当前活跃槽位（实测为 **`boot_b`**，priority 7）。

---

## 4. 解锁 `seccfg`

在 live DA 会话下通过芯片硬件密码外设（`Sej` / `SecCfgV4`）读取当前 `seccfg`（`lock_state == 1`，`hwtype: V3`），计算 `lock_state = 3` 的解锁镜像（保留前 60 字节以外的尾部数据与 dm-verity 设置不变），并做解锁→加锁往返校验确认一致。

---

## 5. 修补 `boot_b`（Magisk 30.7 + 公钥挂载）

在 **WSL 原生 ext4 目录（如 `/tmp`）** 中执行修补（不要直接在 `/mnt/d` 挂载盘上运行 `magiskboot repack`，9p 文件系统 I/O 可能导致打包卡死）：

1. 使用 `boot_patch.sh`（设置 `SOURCEDMODE=true BOOTMODE=false KEEPVERITY=true KEEPFORCEENCRYPT=true PATCHVBMETAFLAG=false RECOVERYMODE=false LEGACYSAR=true`）修补 `boot_b.bin`：
   * 将 legacy SAR 内核中唯一的 `skip_initramfs\0` 等长替换为 `want_initramfs\0`。
   * 注入 Magisk ramdisk 与 `sepolicy` 补丁。
2. 注入本机 ADB 公钥与初始化规则到 `ramdisk.cpio`：
   * `overlay.d/adb_keys`（`0644`）：包含本机 `adbkey.pub` 内容，用于直接覆盖根目录 `/adb_keys`。
   * `overlay.d/sbin/lx04-adb-keys`（`0644`）：同一份公钥文件，供运行时脚本 bind mount 使用。
   * `overlay.d/sbin/lx04-adb-auth.sh`（`0755`）：在开机完成（`sys.boot_completed=1`）后等待 3 秒，校验 `/adb_keys` 挂载与本机公钥存在性，写入诊断版本号 `0x0601` 到 `/config/usb_gadget/g1/bcdDevice` 并重载 UDC。
   * `overlay.d/lx04-adb.rc`（`0644`）：在 `on post-fs-data` 阶段启用 `lx04-adb-authorize`、执行 `mount -o bind /sbin/lx04-adb-keys /adb_keys`、`restorecon /adb_keys`，设置 `service.adb.tcp.port 5555`（开机默认启用 Wi-Fi ADB）与 `persist.sys.usb.config accessory,adb`；在 `on property:sys.boot_completed=1` 同步设置 `adb_enabled 1`、`service.adb.tcp.port 5555`、`restart adbd` 并切换 USB 配置。
3. **关键注意事项**：
   * 所有注入的 `.rc`、`.sh`、密钥文件**必须使用 LF（`\n`）换行符**（`sed -i 's/\r$//'`），否则 Android 内核会因 `#!/system/bin/sh\r` 报找不到解释器而无法执行挂载脚本（表现为 USB 已出现但处于 `unauthorized` 且 `REV_0600` 未变为 `REV_0601`）。
   * 在 Magisk 30.7 中，放在 `overlay.d/sbin/` 下的文件才会映射到运行时的 `/sbin/`，放在 `overlay.d/` 根目录的文件用于直接覆盖 rootfs 同名文件（如 `overlay.d/adb_keys`）。
4. 使用 `magiskboot repack` 重新打包生成 16 MiB（`16777216` 字节）的 `boot_b-adb-v6.img`。

---

## 6. 写入与实机验收

通过 `mtkclient` 再次进入 BROM 后写入解锁后的 `seccfg` 与修补后的 `boot_b-adb-v6.img`，重新插拔 DC 电源正常开机。

实机验收结果：
* **USB 设备枚举**：`USB\VID_18D1&PID_2D01&REV_0601`（`0x0601` 表示公钥挂载与本机公钥校验均已通过）
* **ADB 状态**：`adb devices -l` 显示 `device product:mi_lx04 model:LX04 device:mi_lx04`
* **Root 权限**：`adb shell id` 返回 `uid=0(root) ... context=u:r:su:s0`，`su -c id` 返回 `uid=0(root) ... context=u:r:magisk:s0`
