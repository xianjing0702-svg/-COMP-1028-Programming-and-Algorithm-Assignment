# STZB v3 发卡工具（管理员专用）

这是一个**独立、便携**的 v3（Ed25519 非对称）授权卡密签发工具。
整个文件夹可以拷到任意一台 Windows 机器上使用，**免装 Go**（已带 `cdkgen.exe`）。

> ⚠️ **这个文件夹只能你自己留着，绝对不要发给任何用户。**
> 里面有私钥 `license_private_key.b64`，谁拿到它就能自己无限发卡。

---

## 文件夹里有什么

| 文件 | 作用 |
|---|---|
| `cdkgen.exe` | 发卡程序（已编译，免装 Go） |
| `license_private_key.b64` | **私钥**，签卡用，务必保密 + 离线备份 |
| `发卡.bat` | 双击，按提示填功能/天数/张数即可发卡 |
| `查看用法.bat` | 双击查看完整命令说明 |
| `cards.txt` | 每次发卡自动生成的卡号清单（会被覆盖） |
| `main.go` / `licensecode/` / `go.mod` | 源码，想改或重新编译时用 |
| `.gitignore` | 防止私钥、卡号被 git 误提交 |

---

## 本工具的公钥（重要）

本文件夹私钥对应的公钥是：

```
1d2c4c1247179e9fc99349fe0c36931a83e19bb15c2b2dc3b3ca07a11b89e906
```

**客户端必须内置这串公钥，才会认本工具签发的卡。**

### 一次性操作：把公钥装进客户端
在客户端项目里改一行，然后重新构建、分发客户端：

```
文件：stzbHelperXc-main/internal/licensecode/licensecode.go
把   var PublicKeyHex = "73aeac2e...（旧值）"
改成 var PublicKeyHex = "1d2c4c1247179e9fc99349fe0c36931a83e19bb15c2b2dc3b3ca07a11b89e906"
```

做完这一步之前，本工具发的 v3 卡在旧客户端上**激活不了**（会提示签名不符）。
旧的 v2 卡不受影响，仍然能用。

---

## 日常发卡

### 方式一：双击 `发卡.bat`
按提示输入功能、天数、张数即可。卡号打印在屏幕上，同时写入 `cards.txt`。

### 方式二：命令行（更灵活）
在本文件夹打开 PowerShell / CMD：

```
cdkgen.exe issue -features all -days 365 -count 5
cdkgen.exe issue -features book,chat,tile-info -days 30 -count 10 -out cards.txt
```

参数：
- `-features`：`all`，或逗号分隔的功能键
  （`book battlecall chat mumu-automation ops-tools tile-info`）
- `-days`：有效天数 1–3650，**激活后才开始计时**
- `-count`：张数 1–200
- `-out`：另存文件（可选）

---

## 换一把新私钥（一般不用）

```
cdkgen.exe keygen -force
```

会重新生成密钥对并覆盖私钥文件，然后打印新公钥。
换私钥后：**之前发出去的所有 v3 卡全部作废**，而且客户端要用新公钥重新构建。
除非私钥泄露，否则不要做这件事。

---

## 安全守则（务必遵守）

1. `license_private_key.b64` **只留本机**，离线再备份一份（U 盘等）。绝不进客户端、绝不进 git、绝不发给别人。
2. 给用户的永远是：**客户端程序 + 卡号**，仅此两样。
3. 一码一机：一张卡只能绑一台机器，换机要在服务端解绑。

---

## 关于源码同步（给会改代码的你）

`licensecode/licensecode.go` 是从客户端 `internal/licensecode/licensecode.go` **复制**来的，
目的是让本工具独立于客户端仓库运行。
如果将来客户端改了卡密格式或功能位表（`featureBits`），记得把改动同步到这里并重新 `go build -o cdkgen.exe .`，否则两边会对不上。
